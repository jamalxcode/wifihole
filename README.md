<p align="center"><img src="desktop/frontend/icon.png" width="140" alt="Wifihole: a worm coming out of a hole with a file in its mouth"></p>

# Wifihole

Sends files between your own Mac, Windows and Android devices on the same Wi-Fi. Pair them once, and from then on files simply arrive. There is no account, password or server, files never leave the Wi-Fi, and nobody else on the Wi-Fi can see your devices.

## Download

| | |
|---|---|
| **Android** 10 or later | [Wifihole-android.apk](https://github.com/jamalxcode/wifihole/raw/downloads/Wifihole-android.apk) |
| **Mac** macOS 13 or later, Apple silicon and Intel | [Wifihole-mac.zip](https://github.com/jamalxcode/wifihole/raw/downloads/Wifihole-mac.zip) |
| **Windows** 10 or 11 | [Wifihole-windows.exe](https://github.com/jamalxcode/wifihole/raw/downloads/Wifihole-windows.exe) |

Version 2.6.1. Coming from 2.6.0, install it over the old one or use Check for updates, and your devices stay paired. Coming from anything older, update every device and pair them once more, and on Android uninstall the old app first. Checksums are on the [downloads branch](https://github.com/jamalxcode/wifihole/tree/downloads).

The apps aren't signed with Apple or Microsoft, so the first launch shows a warning:

- **Android:** open the APK and allow the install.
- **Mac:** unzip it, move Wifihole to Applications and open it. If macOS blocks it, go to System Settings > Privacy & Security and choose Open Anyway. Then allow it to find devices on the local network.
- **Windows:** choose More info > Run anyway, then allow it through the firewall on private networks.

![The main screen, transfers with the worm, dark mode, files ready to send, Settings, My devices, Arabic, and the first start](docs/screens.png)

## Use it

1. Open Wifihole on two devices on the same Wi-Fi and choose **Pair a device** on both.
2. Check that both show the same number. That was the only setup.
3. Click a device and choose files, or its small folder button for a whole folder. They arrive in Downloads > Wifihole on the other side.

Other ways to send:

- **Mac and Windows:** drop files on a device, paste what you copied (files, a screenshot, text), or right-click a file and choose **Send with Wifihole**.
- **Android:** share to Wifihole from any app, or press Paste.

A third device only needs pairing with one of the others. The rest learn about it and ask you once whether it's yours.

## What it does

- **Continues after a break.** If the Wi-Fi drops or a device restarts, the transfer carries on from where it stopped.
- **Checks storage first**, and says how much to free up.
- **Says what really went wrong**, with a Retry button.
- **Shows how long is left**, with small pictures of the files. Cancel can be undone for five seconds.
- **Updates itself when you ask.** Settings > Check for updates.
- **Speaks English and Arabic.**
- **Opens at login** on Mac and Windows, if you want it to.
- **Locks out a lost device.** Remove it on any other device. The rest pause it and ask you.

## Privacy

- **No records.** There is no log, history or statistics. The list of transfers is only in memory, gone when you close the app or press Clear list. While a transfer is unfinished, the receiver keeps the partial file and a note of where it belongs, for about a day at most, so it can continue.
- Every transfer goes straight from one device to the other, encrypted with TLS 1.3. The tests record the network traffic and check that no name, file name, content or key can be read in it.
- **Each pair of devices has its own key.** There is no shared one, and no key is ever sent.
- What a device announces on the network is encrypted for one other device, never looks the same twice, and goes to a port that changes every day. It speaks rarely.
- Anything outside your own network is refused, including over a VPN or mobile data.
- While pairing, a device says only what kind it is, such as "Mac". Its name follows once the connection is encrypted.
- The small pictures exist only in memory. What you paste on a computer waits in a temporary file, which goes when you quit.
- **You approve every device.** One that another device brought in can't send or receive until you say yes, so a stolen phone can't let in a friend. Removing a device also removes whatever it brought and nobody approved.
- **Keys are tied to the hardware:** the Secure Enclave on a Mac, the TPM on Windows, and the secure chip on Android. A copy of the files is worthless anywhere else. They stay on that device's own disk, out of cloud backups, Time Machine and Windows roaming profiles.
- **Removing a device needs a yes on each of the others.** Until then it is paused.
- **Received files are readable by your account only**, also in a shared folder.
- **Optional lock**, with a fingerprint, face or PIN on Android, Touch ID on a Mac and Windows Hello on a PC.
- **The internet is used for one thing only:** when you press **Check for updates**, the app asks GitHub for the newest version. It never checks by itself. GitHub sees your internet address, as with any website, and nothing about you or your devices. The app only accepts an update signed with the owner's key.
- Android notifications name neither the file nor the device.
- The Android app asks for no permissions unless you turn on receiving in the background or install an update.

The details are in [PROTOCOL.md](PROTOCOL.md). It hasn't had an independent security review.

## Design

[docs/DESIGN.md](docs/DESIGN.md) tells how the app came about: what was asked for, the decisions, what was turned down and why, what it doesn't protect against, and ideas for later.

## Limits

- Devices must be on the same network. Guest Wi-Fi often blocks devices from seeing each other.
- Links inside folders and empty folders are skipped, so zip a Mac `.app` before sending it.
- Android doesn't let apps read the whole Downloads folder or the top of the storage. Pick a folder inside them.
- On Windows, minimise the window to keep receiving; closing it quits. On Mac, closing hides it.
- On Mac, right-click sending and opening at login need the app to be in Applications.

## Build it

On a Mac, double-click **Build Wifihole.command**. It builds the Mac app and installs it, then the Windows and Android apps, and puts all three in `dist/`. The first time it fetches the tools it needs. After that, Mac and Windows take well under a minute.

**Automatic builds.command** switches on a small helper that builds whenever `build/request` gets new text, for working on the code without being at the Mac. Double-click it again to remove the helper.

From a terminal:

```
build/build.sh            everything
build/build.sh mac        only one: mac, windows or android
build/build.sh dev        opens the app and updates it while you edit
build/build.sh test       checks the code and runs the tests
build/build.sh race       the same, looking for timing mistakes
build/build.sh window     tests the window and the Arabic
build/build.sh mactest    checks the built Mac app
build/build.sh wintest    makes a test to double-click on a Windows PC
```

You need Go, and Xcode's command line tools on a Mac. Nothing is built on GitHub unless you start the check by hand under Actions.

Android only installs an update signed with the same key. The real key goes in `private/`, which git ignores. Without it, the script makes a throwaway key.

## Inside

- `desktop/core/`: the engine, in Go, the same one on every device. It uses only Go's standard library.
- `desktop/`: the Mac and Windows app, in Go, with its window in `frontend/`
- `desktop/mobile/`: the engine as Android sees it
- `android/`: the Android screens, in Java, because Android needs them
