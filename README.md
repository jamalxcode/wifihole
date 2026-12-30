<p align="center"><img src="desktop/frontend/icon.png" width="140" alt="Wifihole: a worm coming out of a hole with a file in its mouth"></p>

# Wifihole

Sends files between your own Mac, Windows and Android devices on the same Wi-Fi. Pair them once, and from then on files simply arrive. There is no account, password, server or internet connection, and nobody else on the Wi-Fi can see your devices.

## Download

| | |
|---|---|
| **Android** 10 or later | [Wifihole-android.apk](https://github.com/jamalxcode/wifihole/raw/downloads/Wifihole-android.apk) |
| **Mac** macOS 11 or later, Apple silicon and Intel | [Wifihole-mac.zip](https://github.com/jamalxcode/wifihole/raw/downloads/Wifihole-mac.zip) |
| **Windows** 10 or 11 | [Wifihole-windows.exe](https://github.com/jamalxcode/wifihole/raw/downloads/Wifihole-windows.exe) |

Version 2.0.0. Version 1 can't talk to version 2, so update every device. Checksums are on the [downloads branch](https://github.com/jamalxcode/wifihole/tree/downloads).

The apps aren't signed with Apple or Microsoft, so the first launch shows a warning:

- **Android:** open the APK and allow the install.
- **Mac:** unzip it, move Wifihole to Applications and open it. If macOS blocks it, go to System Settings > Privacy & Security and choose Open Anyway. Then allow it to find devices on the local network.
- **Windows:** choose More info > Run anyway, then allow it through the firewall on private networks.

![Pairing, the main screen and a transfer](docs/screens.png)

## Use it

1. Open Wifihole on two devices on the same Wi-Fi and choose **Pair a device** on both.
2. Check that both show the same number. That was the only setup.
3. Click a device and choose files or a folder. They arrive in Downloads > Wifihole on the other side.

Other ways to send:

- **Mac and Windows:** drop files on a device, or right-click a file and choose **Send with Wifihole**.
- **Android:** share to Wifihole from any app.

A third device only needs pairing with one of the others, and the rest learn about it.

## What it does

- **Continues after a break.** If the Wi-Fi drops or a device restarts, the transfer carries on from where it stopped.
- **Checks storage first**, and says how much to free up.
- **Says what really went wrong**, with a Retry button.
- **Opens at login** on Mac and Windows, if you want it to.
- **Locks out a lost device.** Remove it on any other device.

## Privacy

- Files go straight from one device to the other, encrypted with TLS 1.3.
- What a device announces on the network is encrypted and looks different every time. Only your own devices can read it.
- Anything outside your own network is refused, including over a VPN or mobile data.
- The Android app asks for no permissions unless you turn on receiving in the background.

The details are in [PROTOCOL.md](PROTOCOL.md). It hasn't had an independent security review.

## Design

[docs/DESIGN.md](docs/DESIGN.md) tells how the app came about: the decisions, what was turned down and why, and ideas for later.

## Limits

- Devices must be on the same network. Guest Wi-Fi often blocks devices from seeing each other.
- Links inside folders and empty folders are skipped, so zip a Mac `.app` before sending it.
- Android doesn't let apps read the whole Downloads folder or the top of the storage. Pick a folder inside them.
- On Windows, minimise the window to keep receiving; closing it quits. On Mac, closing hides it.
- On Mac, right-click sending and opening at login need the app to be in Applications.

## Inside

- `desktop/`: Mac and Windows. The engine is Go, in `core/`, and the window is in `frontend/`.
- `android/`: Android, in Java without libraries. Its `core/` is the same engine and has no Android code in it.
- `tests/run.sh` runs the two engines against each other. `tests/phone.sh`, `mac.sh` and `windows.ps1` test the real apps.

Every push to `main` builds and tests all three.

### Build it yourself

- Mac or Windows: install Go and [Wails](https://wails.io), then `cd desktop && wails build`
- Android: make a throwaway key, then build:

```
mkdir -p android/signing
keytool -genkeypair -keystore android/signing/test.p12 -storetype PKCS12 -storepass testing -alias wifihole -keyalg RSA -keysize 2048 -validity 365 -dname CN=test
cd android && gradle assembleRelease
```

Android only installs an update signed with the same key, so the real one is kept outside this repo.
