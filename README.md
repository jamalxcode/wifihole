# Wifihole

Sends files between Mac, Windows and Android on the same Wi-Fi. No account, password, server or internet.

- `desktop/` Mac and Windows app: Go engine in `core/`, window in `frontend/` (Wails)
- `android/` Android app: Java, no libraries. `core/` is the same engine with no Android code in it
- `tests/run.sh` runs the two engines against each other; `tests/phone.sh` does it with the real app in an emulator
- [PROTOCOL.md](PROTOCOL.md) how devices find and trust each other

Every push to `main` builds all three and tests them; the files are attached to that run under Actions.

## Build it yourself

- Mac or Windows: install Go and [Wails](https://wails.io), then `cd desktop && wails build`
- Android: make a throwaway key, then build:

```
mkdir -p android/signing
keytool -genkeypair -keystore android/signing/test.p12 -storetype PKCS12 -storepass testing -alias wifihole -keyalg RSA -keysize 2048 -validity 365 -dname CN=test
cd android && gradle assembleRelease
```

Android only installs an update signed with the same key, so the real one is kept outside this repo.

## Limits

- Devices must be on the same network. Guest Wi-Fi often blocks devices from seeing each other.
- Folders can be sent from a computer, not from the phone. Links inside folders and empty folders are skipped, so zip a Mac `.app` before sending it.
- On Windows, minimise the window to keep receiving; closing it quits. On Mac, closing hides it.
