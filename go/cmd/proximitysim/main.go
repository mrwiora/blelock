// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

// proximitysim simulates a Bluetooth LE device for proximitylockd (or the
// kded6 module) on private D-Bus buses.
//
//	proximitysim serve                      start private buses + fakes (foreground)
//	proximitysim exec -- proximitylockd     run a program against the simulated buses
//	eval "$(proximitysim env)"              or export the environment into a shell
//	proximitysim distance 1.5               place the device at 1.5 m
//	proximitysim walk 10 20                 walk to 10 m within 20 s
//	proximitysim watch                      follow the daemon's status
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"

	"proximitylock/internal/config"
	"proximitylock/internal/privatebus"
	"proximitylock/internal/sim"
	"proximitylock/internal/status"
	"proximitylock/internal/textutil"
)

const usage = `usage: proximitysim [-dir DIR] COMMAND [ARGS]

Simulator:
  serve [-address AA:BB:CC:DD:EE:FF] [-name NAME] [-p0 DBM] [-n EXP] [-jitter DB]
                          start private buses, fake bluetoothd/screen locker/logind (foreground)
  env                     print shell exports for the simulated buses (eval "$(proximitysim env)")
  exec -- CMD [ARGS]      run CMD with the simulated buses and simulator config dir

Device:
  distance METRES         advertise at this distance
  rssi DBM                advertise with this RSSI
  jitter DB               packet-to-packet RSSI variation (0..20)
  walk METRES SECONDS     move linearly to METRES within SECONDS
  advertise on|off        device in / out of radio range
  power on|off            adapter on / off
  paired on|off           re-add the device paired / unpaired
  remove | add            remove / re-add the device
  name TEXT               change the device name
Session:
  unlock                  unlock the simulated screen
  lock-behaviour normal|ignore|fail|fail-all
Observe:
  status                  simulator state
  notifications           desktop notifications the daemon sent
  watch                   follow the daemon's org.kde.proximitylockd.Status1 signals

DIR defaults to $XDG_RUNTIME_DIR/proximitysim.
`

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "proximitysim:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("proximitysim", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dir := fs.String("dir", "", "state directory")
	if err := fs.Parse(args); err != nil || fs.NArg() == 0 {
		fmt.Fprint(os.Stderr, usage)
		return errors.New("missing command")
	}
	if *dir == "" {
		rt := os.Getenv("XDG_RUNTIME_DIR")
		if rt == "" || !filepath.IsAbs(rt) {
			return errors.New("XDG_RUNTIME_DIR not set; pass -dir")
		}
		*dir = filepath.Join(rt, "proximitysim")
	}
	cmd, rest := fs.Arg(0), fs.Args()[1:]
	switch cmd {
	case "serve":
		return serve(*dir, rest, out, nil)
	case "env":
		env, err := readEnv(*dir)
		if err != nil {
			return err
		}
		for _, k := range envKeys {
			fmt.Fprintf(out, "export %s='%s'\n", k, env[k])
		}
		return nil
	case "exec":
		return execWithEnv(*dir, rest)
	case "watch":
		return watch(*dir, out, nil)
	}
	return control(*dir, cmd, rest, out)
}

// ---- serve ----------------------------------------------------------------

var envKeys = []string{"DBUS_SESSION_BUS_ADDRESS", "DBUS_SYSTEM_BUS_ADDRESS", "XDG_CONFIG_HOME"}

func serve(dir string, args []string, out io.Writer, stop <-chan struct{}) error {
	opts := sim.DefaultOptions()
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&opts.DeviceAddress, "address", opts.DeviceAddress, "")
	fs.StringVar(&opts.DeviceName, "name", opts.DeviceName, "")
	fs.Float64Var(&opts.Calibration.RSSIAtOneMeter, "p0", opts.Calibration.RSSIAtOneMeter, "")
	fs.Float64Var(&opts.Calibration.PathLossExponent, "n", opts.Calibration.PathLossExponent, "")
	fs.IntVar(&opts.Jitter, "jitter", opts.Jitter, "")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		return errors.New("serve: invalid arguments (see usage)")
	}
	if err := ensurePrivateDir(dir); err != nil {
		return err
	}
	busDir := filepath.Join(dir, "bus")
	if err := ensurePrivateDir(busDir); err != nil {
		return err
	}
	// Only buses started here are ever used: the simulator must not claim
	// org.freedesktop.ScreenSaver or org.bluez anywhere real.
	system, err := privatebus.Start(busDir)
	if err != nil {
		return err
	}
	defer system.Close()
	session, err := privatebus.Start(busDir)
	if err != nil {
		return err
	}
	defer session.Close()

	s, err := sim.Start(system.Address, session.Address, opts)
	if err != nil {
		return err
	}
	defer s.Close()

	cfgDir := filepath.Join(dir, "config")
	if err := ensurePrivateDir(cfgDir); err != nil {
		return err
	}
	if err := writeSampleConfig(cfgDir, opts); err != nil {
		return err
	}
	env := map[string]string{
		"DBUS_SESSION_BUS_ADDRESS": session.Address,
		"DBUS_SYSTEM_BUS_ADDRESS":  system.Address,
		"XDG_CONFIG_HOME":          cfgDir,
	}
	if err := writeEnv(dir, env); err != nil {
		return err
	}
	defer os.Remove(filepath.Join(dir, "env"))

	fmt.Fprintf(out, "Simulator running (device %s). In another shell:\n", opts.DeviceAddress)
	fmt.Fprintf(out, "  proximitysim exec -- proximitylockd      # daemon on the simulated buses\n")
	fmt.Fprintf(out, "  proximitysim watch                       # follow its estimate\n")
	fmt.Fprintf(out, "  proximitysim distance 1; proximitysim walk 10 20\n")
	fmt.Fprintf(out, "Daemon config: %s\n", filepath.Join(cfgDir, config.DirName, config.FileName))

	sig := make(chan os.Signal, 2)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sig)
	select {
	case <-sig:
	case <-stop:
	}
	return nil
}

// ensurePrivateDir creates dir 0700 or checks an existing one: a real
// directory (no symlink), owned by us, not accessible to others.
func ensurePrivateDir(dir string) error {
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !fi.IsDir() || !ok || int(st.Uid) != os.Getuid() || fi.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("%s must be a directory owned by you with mode 0700", dir)
	}
	return nil
}

func writeSampleConfig(cfgDir string, opts sim.Options) error {
	dir := filepath.Join(cfgDir, config.DirName)
	if err := ensurePrivateDir(dir); err != nil {
		return err
	}
	path := filepath.Join(dir, config.FileName)
	if _, err := os.Lstat(path); err == nil {
		return nil // keep the user's edits
	}
	text := fmt.Sprintf("[General]\nEnabled=true\nDeviceAddress=%s\nLockDistance=3\nHysteresis=1\nLockDelay=5\nSignalLossTimeout=10\n\n"+
		"[Calibration]\nRssiAtOneMeter=%d\nPathLossExponent=%g\n",
		opts.DeviceAddress, int(opts.Calibration.RSSIAtOneMeter), opts.Calibration.PathLossExponent)
	return os.WriteFile(path, []byte(text), 0o600)
}

func writeEnv(dir string, env map[string]string) error {
	var b strings.Builder
	for _, k := range envKeys {
		if !safeEnvValue(env[k]) {
			return fmt.Errorf("unsafe value for %s", k)
		}
		fmt.Fprintf(&b, "%s='%s'\n", k, env[k])
	}
	tmp := filepath.Join(dir, ".env.tmp")
	if err := os.WriteFile(tmp, []byte(b.String()), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "env"))
}

func safeEnvValue(v string) bool {
	return v != "" && len(v) < 1024 && !strings.ContainsAny(v, "'\n\r\x00")
}

// readEnv parses the env file strictly: known keys, quoted values, size limit.
func readEnv(dir string) (map[string]string, error) {
	path := filepath.Join(dir, "env")
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("simulator not running (no %s)", path)
	}
	if !fi.Mode().IsRegular() || fi.Size() > 4096 {
		return nil, fmt.Errorf("%s is not a valid env file", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	env := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		key, val, ok := strings.Cut(line, "=")
		if !ok || len(val) < 2 || val[0] != '\'' || val[len(val)-1] != '\'' {
			return nil, fmt.Errorf("%s: malformed line", path)
		}
		val = val[1 : len(val)-1]
		known := false
		for _, k := range envKeys {
			known = known || k == key
		}
		if !known || !safeEnvValue(val) {
			return nil, fmt.Errorf("%s: unexpected entry %q", path, key)
		}
		env[key] = val
	}
	for _, k := range envKeys {
		if env[k] == "" {
			return nil, fmt.Errorf("%s: missing %s", path, k)
		}
	}
	return env, nil
}

func execWithEnv(dir string, args []string) error {
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	if len(args) == 0 {
		return errors.New("exec: missing command")
	}
	env, err := readEnv(dir)
	if err != nil {
		return err
	}
	path, err := exec.LookPath(args[0])
	if err != nil {
		return err
	}
	environ := os.Environ()
	for _, k := range append(envKeys, "XDG_SESSION_ID", "CONFIGURATION_DIRECTORY") {
		environ = withoutVar(environ, k)
	}
	for _, k := range envKeys {
		environ = append(environ, k+"="+env[k])
	}
	return syscall.Exec(path, args, environ)
}

func withoutVar(environ []string, key string) []string {
	out := environ[:0:0]
	for _, kv := range environ {
		if !strings.HasPrefix(kv, key+"=") {
			out = append(out, kv)
		}
	}
	return out
}

// ---- client ---------------------------------------------------------------

func connectTo(dir, key string) (*dbus.Conn, error) {
	env, err := readEnv(dir)
	if err != nil {
		return nil, err
	}
	return dbus.Connect(env[key])
}

func onOff(v string) (bool, error) {
	switch v {
	case "on":
		return true, nil
	case "off":
		return false, nil
	}
	return false, fmt.Errorf("expected on or off, got %q", v)
}

// controlCall maps a command to a method call of the simulator interface.
func controlCall(cmd string, args []string) (method string, callArgs []interface{}, err error) {
	need := func(n int) error {
		if len(args) != n {
			return fmt.Errorf("%s: expected %d argument(s)", cmd, n)
		}
		return nil
	}
	switch cmd {
	case "distance":
		if err = need(1); err == nil {
			var m float64
			if m, err = strconv.ParseFloat(args[0], 64); err == nil {
				return "SetDistance", []interface{}{m}, nil
			}
		}
	case "rssi":
		if err = need(1); err == nil {
			var v int64
			if v, err = strconv.ParseInt(args[0], 10, 16); err == nil {
				return "SetRssi", []interface{}{int16(v)}, nil
			}
		}
	case "jitter":
		if err = need(1); err == nil {
			var v uint64
			if v, err = strconv.ParseUint(args[0], 10, 32); err == nil {
				return "SetJitter", []interface{}{uint32(v)}, nil
			}
		}
	case "walk":
		if err = need(2); err == nil {
			var to float64
			var secs uint64
			if to, err = strconv.ParseFloat(args[0], 64); err == nil {
				if secs, err = strconv.ParseUint(args[1], 10, 32); err == nil {
					return "Walk", []interface{}{to, uint32(secs)}, nil
				}
			}
		}
	case "advertise", "power", "paired":
		if err = need(1); err == nil {
			var on bool
			if on, err = onOff(args[0]); err == nil {
				m := map[string]string{"advertise": "SetAdvertising", "power": "SetPowered", "paired": "SetPaired"}[cmd]
				return m, []interface{}{on}, nil
			}
		}
	case "remove", "add", "unlock", "status", "notifications":
		if err = need(0); err == nil {
			m := map[string]string{"remove": "RemoveDevice", "add": "AddDevice", "unlock": "Unlock", "status": "Status", "notifications": "Notifications"}[cmd]
			return m, nil, nil
		}
	case "name":
		if err = need(1); err == nil {
			return "SetName", []interface{}{args[0]}, nil
		}
	case "lock-behaviour":
		if err = need(1); err == nil {
			return "SetLockBehaviour", []interface{}{args[0]}, nil
		}
	default:
		err = fmt.Errorf("unknown command %q (see usage)", cmd)
	}
	return "", nil, err
}

func control(dir, cmd string, args []string, out io.Writer) error {
	method, callArgs, err := controlCall(cmd, args)
	if err != nil {
		return err
	}
	conn, err := connectTo(dir, "DBUS_SYSTEM_BUS_ADDRESS")
	if err != nil {
		return err
	}
	defer conn.Close()
	call := conn.Object(sim.Name, sim.Path).Call(sim.Interface+"."+method, 0, callArgs...)
	if call.Err != nil {
		return call.Err
	}
	if method == "Notifications" {
		var list []struct {
			Summary, Body string
			Urgency       byte
		}
		if err := call.Store(&list); err != nil {
			return err
		}
		for _, n := range list {
			fmt.Fprintf(out, "[%d] %s — %s\n", n.Urgency, textutil.ForDisplay(n.Summary), textutil.ForDisplay(n.Body))
		}
		return nil
	}
	if method == "Status" {
		var st map[string]dbus.Variant
		if err := call.Store(&st); err != nil {
			return err
		}
		for _, k := range sim.SortedKeys(st) {
			fmt.Fprintf(out, "%-22s %s\n", k, formatValue(st[k]))
		}
	}
	return nil
}

// formatValue renders a variant for the terminal; strings are sanitised
// (device names are remote controlled and could carry escape sequences).
func formatValue(v dbus.Variant) string {
	switch x := v.Value().(type) {
	case string:
		return strconv.Quote(textutil.ForDisplay(x))
	case float64:
		return strconv.FormatFloat(x, 'f', 2, 64)
	default:
		return fmt.Sprint(x)
	}
}

// ---- watch ----------------------------------------------------------------

func formatStatus(st map[string]dbus.Variant) string {
	var b strings.Builder
	b.WriteString(time.Now().Format("15:04:05"))
	estimate := st["HasEstimate"].Value() == true
	for _, k := range []string{"State", "Distance", "Rssi", "Available", "LockReason", "DeviceName", "Message"} {
		if (k == "Distance" || k == "Rssi") && !estimate {
			continue
		}
		if v, ok := st[k]; ok {
			fmt.Fprintf(&b, " %s=%s", k, formatValue(v))
		}
	}
	return b.String()
}

func watch(dir string, out io.Writer, stop <-chan struct{}) error {
	conn, err := connectTo(dir, "DBUS_SESSION_BUS_ADDRESS")
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.AddMatchSignal(dbus.WithMatchObjectPath(status.Path), dbus.WithMatchInterface("org.freedesktop.DBus.Properties"),
		dbus.WithMatchMember("PropertiesChanged"), dbus.WithMatchArg(0, status.Interface)); err != nil {
		return err
	}
	ch := make(chan *dbus.Signal, 32)
	conn.Signal(ch)

	current := map[string]dbus.Variant{}
	if err := conn.Object(status.BusName, status.Path).Call("org.freedesktop.DBus.Properties.GetAll", 0, status.Interface).Store(&current); err != nil {
		fmt.Fprintln(out, "daemon not running yet; waiting for status changes")
	} else {
		fmt.Fprintln(out, formatStatus(current))
	}
	sig := make(chan os.Signal, 2)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sig)
	for {
		select {
		case s, ok := <-ch:
			if !ok {
				return errors.New("lost the simulated session bus")
			}
			if len(s.Body) == 3 {
				if changed, ok := s.Body[1].(map[string]dbus.Variant); ok {
					for k, v := range changed {
						current[k] = v
					}
					fmt.Fprintln(out, formatStatus(current))
				}
			}
		case <-sig:
			return nil
		case <-stop:
			return nil
		}
	}
}
