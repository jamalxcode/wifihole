# Wifihole

<img src="desktop/frontend/icon.png" width="96" alt="">

Sends files between your own Mac, Windows and Android devices on the same Wi-Fi. Pair them once; after that files simply arrive. No account, password, server or internet, and nobody else on the Wi-Fi can see your devices.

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
- Links inside folders and empty folders are skipped, so zip a Mac `.app` before sending it.
- Android doesn't let apps read the whole Downloads folder or the top of the storage. Pick a folder inside them.
- On Windows, minimise the window to keep receiving; closing it quits. On Mac, closing hides it.
- On Mac, right-click sending and opening at login need the app to be in Applications.
