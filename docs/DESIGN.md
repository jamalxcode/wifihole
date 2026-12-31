# How Wifihole was designed

Jamal Faisal Almutawa asked for the app, tested the ideas against how he works, and made the decisions. Claude wrote the code. This page keeps the reasoning, so a later change doesn't undo a decision by accident.

## The idea

The first request, in short: something like AirDrop that works across Windows, Mac and Android. Choose a file, choose a device, done. Privacy comes first, there are no passwords or accounts, and it only works on the same Wi-Fi.

## How it changed

| Step | What was decided |
|---|---|
| First version, called Wormhole | Any device on the Wi-Fi was visible. Each transfer asked to Accept, and both screens showed a 4-digit number. |
| New name | Wormhole became **Wifihole**. |
| Critique, 20 suggestions | Chosen: open at login, resume, a storage check, true error reasons, right-click send, folders from Android, Retry, and hiding the device's identity on the network. |
| Turned down | A menu bar or tray icon: it should be an app and nothing else. Sending to several devices at once: not needed. |
| The big change | It's personal. Pair your own devices once and never set it up again. |
| Privacy, again | No records, audits or logs of any kind, and every transfer encrypted. A diagnostic log had just been written, and was taken out again. |
| One engine, built at home | The Android app moved to the same Go engine as the others, and everything is compiled on the Mac instead of GitHub. |
| The new look (2.2) | Bigger wormhole, the worm carries the files, one click fewer to send, time left, undo, small pictures, and Arabic. |
| The icon | A worm coming out of its hole with a file in its mouth. |

## What the big change did

Version 1 was built for strangers in the same room, so it had to ask every time. Once every device belongs to one person, most of that disappears:

- **No Accept button.** Being paired is the permission.
- **No visible or hidden switch.** Nobody else can see the device at all.
- **Pair with one, then just say yes.** A new phone pairs with the Mac. The PC learns about it from the Mac and asks once. Until 2.4 it didn't ask, which would have let a stolen device bring in others.
- **Losing a device is covered.** Remove it on any other device and the shared key changes, so the lost one is locked out. A device that was off at the time locks it out as soon as it next meets one of the others.

## Principles

1. **Nothing to remember.** No password, account or code to type. Pairing means looking at two numbers.
2. **The network is not trusted.** Someone else on the same Wi-Fi should learn nothing: no names, no fixed ids, no reply when they knock.
3. **It never leaves the Wi-Fi.** There is no server to trust or to switch off.
4. **Say what really happened.** "Galaxy is short of storage. Free up 1.4 GB there" beats "Transfer failed".
5. **A break is not a failure.** Wi-Fi drops and laptops sleep, so a transfer waits and carries on.
6. **Ask for as little as possible.** The Android app asks for no permissions unless you turn on receiving in the background.
7. **Keep no records.** Who sent what is written down nowhere.
8. **Never replace a file.** A second copy gets a (1).

## Choices behind the code

- **One engine, in Go.** Version 2.0 had a second one in Java for Android, so everything had to be fixed twice. Since 2.1 the Go one runs everywhere, and Java only draws the Android screens.
- **No libraries in the engine.** Less to trust, and nothing to keep updated for security.
- **A small window made with Wails.** It uses the web view each system already has, so the app stays around 10 MB.
- **The diagram.** The main screen is the textbook drawing of a wormhole. Your devices sit on the rim, and files travel along its lines while they move.

- **Orange moves, red fails, blue is selected.** In 2.1 red meant all three, so a working transfer looked like an error.
- **The worm has a job.** It comes up when files arrive and goes down when they leave. It never moves just for show.
- **One list of words.** `desktop/frontend/words/ar.json` holds the Arabic for all three apps, the engine's messages included. The English sentence is the key.
- **Undo instead of "Are you sure?"** Cancel waits five seconds, unless the transfer would be over by then.

- **Updates only on request.** An automatic check would tell GitHub every day that you use the app, so there is a button instead. Updates are signed, because the download page is the one place outside your own devices that the app listens to.

## Ideas for later

Suggested but not chosen yet:

- Send the clipboard: copy on one device, open on another
- A photo picker on Android
- Devices passing an update to each other, without the internet
- Pairing by QR code, for routers that block discovery
- Apple and Microsoft signing, so the first launch shows no warning
