# Working on Wifihole

The owner's Mac is where Wifihole is written, tested, built and packaged. The owner may be away: work without routine questions, make reasonable reversible decisions, and finish writing, building and testing before reporting.

## Where things run

- **macOS itself** does all testing, building and signing. Directly: `build/build.sh JOB`. From a session without a macOS shell: write `JOB <anything new>` to `build/request`, then wait for `FINISHED <exit code> JOB ...` as the last line of `dist/build-output.txt`. This needs the helper that `Automatic builds.command` switches on.
- **Jobs:** `check`, `test`, `race`, `window`, `mactest`, `phone`, `emulator`, `wintest`, `relcheck`, `mac`, `windows`, `android`, `all`. As a request to the helper, `all` runs the tests first; `build/build.sh all` doesn't.
- **Before a release:** `test`, `race`, `window`, `all`, then `mactest`, `emulator` and `relcheck`. `phone` checks a phone on USB, `tests/usb-phone.sh pair` also pairs and sends with someone holding it, and `wintest` makes a zip to double-click on a Windows PC. Say plainly what wasn't run on a real device.
- **Publishing:** `build/publish.sh` only checks. `build/publish.sh VERSION` publishes.
- **A Linux VM on the Mac**, if that is the only shell: edit files here, and nothing else. It has no Go, Swift or Android tools.
- **A cloud workspace:** only for what the Mac can't do, such as drawing pictures of the window. Say so when it is used.

## Rules

- No GitHub Actions and no remote builds. GitHub stores the code and the downloads.
- Publish a release only when the owner asks for it.
- Edit this folder directly. Don't clone it again. Don't clear the Go or Gradle caches.
- Run independent jobs at the same time when they don't share files. Fix build and test errors without asking.
- If one thing is blocked, go on with the rest and say what is missing.
- Keep all code, features, versions, keys and security measures unless asked to change them.
- `private/` holds the signing keys. They exist only on this Mac: never print them, copy them or commit them.
- The app keeps no records, logs or history, and uses the internet only for Check for updates.
- The version is in four places: `desktop/update/update.go`, `desktop/wails.json`, `android/app/build.gradle` (name and code) and `README.md`. Notes for the update are in `build/notes.txt`, one line in English and one in Arabic.
- New words on screen also go into `desktop/frontend/words/ar.json`.

`PROTOCOL.md` says how devices talk, and `docs/DESIGN.md` says what was decided and why.
