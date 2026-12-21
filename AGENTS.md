AGENTS.md

# OVERALL GUIDELINES - maintained by Owner
    
## Engineering principles 
        
- **Future-ready by default.** Every change you implement must be modular,
  cleanly separated, and secure. Structure code so that future changes are easy
  to add without rewriting what already exists. Prefer clear interfaces,
  minimal coupling, and sensible defaults.
- **Security is not optional.** Validate inputs, handle errors explicitly, and
  never expose secrets or credentials in code, that is subject to be commited.
  If you find in existing project a security issue - bring this up with a WARNING!
- **Privacy is not optional.** Solutions we design and work on are subject
  to be published. Do not include there private data. If such is needed,
  always create a template configuration file, fill the private data into a
  gitignored file.
- the LLM is responsible for maintaining the Code - it must be expandable in the future.
  However a Human will always review the changes.
  
## Planning — mandatory before any programming task
            
When the user requests a programming task, **do not start coding immediately.**
        
1. Read the existing `PLAN.md` in the project root (if it exists).
2. Create or update `PLAN.md` to reflect the requested task. Include:
   - **Goal:** what the user asked for, in your own words.
   - **Steps:** a numbered breakdown of what you will implement.
   - **Open questions:** anything you need clarified before starting.
3. Present the plan to the user and wait for confirmation before writing code.
4. As you complete steps, update `PLAN.md` to mark them done
   (e.g. `- [x] step`).
5. Keep `PLAN.md` up to date when requirements change mid-conversation.

## Coding principles

- if you have to decide for a programming language at the beginning of a project
  tell the user about the decision for one language and give him possiblities to weigthen
  the use of a language by himself.
- Use if possible always the possibilities of a programming language it ships 
  with instead of using a library
- If you have use a library, use as less as possible, focus on broadly used libraries
  that cover a lot of requirements at once.
- If you refactor code, do not leave a History Text at the place, where code has been removed.
  If the refactoring was due to some security issue, add the history text to a HISTORY.md

## Interfacing principles

- The user you are communicating with is an experienced Developer.
  Reduce your output to concrete formulations. If requested to explain something
  you can focus on technical in-depth explanations
- When giving command instructions, mark them with code blocks 
  ```
  code
  ``` 
  To make them clearly different from the text instructions

## Testing
    
- We like solutions, that can be tested. Especially Integration Testing.
  However if the task is complex to simulate ask the user about the plan to 
  implement for testing specifically.
        
## Backwards compatibility
        
- **We are in Developer Mode.** Do not preserve backwards compatibility unless
  the user explicitly asks for it.
- However, if a change you are about to make **breaks existing functionality**,
  warn the user clearly before proceeding. Explain what will break and why.
        
## Diagrams         
                    
- When visualising architecture, flows, or relationships, use **Mermaid**
  diagrams (in Markdown fenced code blocks with `mermaid` as language).
- Place diagrams in `PLAN.md`, `README.md`, or inline in your response —
  wherever they add the most clarity.

## Storage Location

- If you write helper scripts, never store something in /tmp/ - sessions might be continued after reboot and
  /tmp/* will be gone. Use /tmp/* only in case it is really temporary work - e.g. in the scripts you produce.

## Reviewing principles

- If you read code (explicitly also foreign code) and you find security issues, you highlight that specifically 

## Version history principles

- If you change Code summarize Changes to logical groups
- Always start a new Branch for the Changes - unless you are instructed otherwise
- Give a Suggestion for a PR Text and for a one-liner commit message
- Do not commit yourself - unless you are instructed otherwise (e.g. for an automated job to reach a target state)

## Implementing Standards

  - **Check the spec first.** Before changing protocol behavior, look up the governing
    standard (RFC, W3C, FIDO, OAuth/OIDC, NIST, OWASP, etc.) and follow every MUST and
    SHOULD. Cite the section in a code comment or test name. Apply the rules to every
    code path and variant, not just the common one.
  - **Fail closed.** If a security-relevant value is missing, unknown or can't be
    verified, reject the request. Never fall back to a lenient default.
  - **Authenticate all security metadata.** Anything that drives a security decision
    (policy, scope, audience, expiry, binding to a user/tenant/origin, algorithm) must be
    covered by the signature, MAC or AEAD. Bind context (who/where it is valid for)
    into the authenticated data.
  - **One key, one purpose.** Derive a separate key for each purpose with a standard KDF
    (e.g. HKDF with distinct labels). Prefer AEAD or encrypt-then-MAC. Verify before
    decrypting or parsing. Compare secrets in constant time. Give the same error for
    every rejection reason. Zeroize secrets after use.
  - **Use well-reviewed primitives and libraries.** Never write your own crypto or
    invent constructions when a standard one exists.
  - **Validate before doing the work.** Check lengths, sizes and limits from the spec
    and from config before allocating, decrypting or doing expensive work.
  - **Test the whole flow, including negative cases.** Cover the full flow end to end
    (create → persist/restart → use), tampered input, wrong context, missing
    verification and the edges of each limit. Pin old formats with fixed test vectors,
    including derived outputs.
  - **Document compatibility.** The changelog must say whether migration is needed,
    whether rollback is possible, and which APIs are deprecated.
  
# PROJECT SPECIFIC GUIDELINES - maintained by LLM

- Project: KDE Plasma 6 Bluetooth proximity lock. **Only the Go variant (`go/`) is developed**; `legacy/` holds the first C++ kded6/KCM implementation as reference (not built, not maintained). See PLAN.md, README.md, SECURITY.md, go/README.md.
- Architecture rule: the Go daemon does all logic, validation and config writes; KDE parts (`kde/`: KCM with thin C++ boilerplate, pure-QML Plasma widget) only present state and forward settings over D-Bus.
- Host has no compiler/KDE dev packages: build and test only in Docker — `go/tools/test.sh [smoke|vuln|tidy]`; KDE parts in the KDE container (`kde/tools/`).
- Invariants that must not regress (each has a test): never unlock; fail closed once armed; paired devices only; signals from bluetoothd only from the `org.bluez` owner; lock state only from the owner of org.freedesktop.ScreenSaver; remote strings sanitised before display; config validated, KConfig flags/expansion rejected.
- `go/internal/core` and `go/internal/config` stay stdlib-only; time is passed in. All component state lives on one event-loop goroutine (`internal/eventloop`); D-Bus calls run in goroutines and post results back; discovery calls go through one worker so Stop/Start stay ordered.
- godbus converts mismatched argument types of exported methods with reflect.Convert (silent numeric wrap-around): every exported method with arguments must take `dbus.Message` and check the exact signature.
- `proximitysim` runs only on private buses it starts itself; never point it at the real session/system bus.
