# How Wifihole talks (version 2)

Everything stays on the local network. There is no server, and the engine contains no internet address. The one exception is the update check, at the end.

**Identity.** Each device makes its own P-256 key and a certificate whose only text is "wifihole". The certificate's SHA-256 is the device's fingerprint. Only paired devices ever see it.

**My devices.** Paired devices share one random 256-bit key and a list of members. The key is handed over once, when pairing, and new members are passed on whenever two devices talk. A member that this device wasn't paired with by hand is only listed: nothing is sent to it or taken from it, not even news, until someone approves it here. It gets the reason `unapproved`. Approvals are private to each device and never sent. A device that has just been paired trusts the members it is given at that moment. Removing a device makes a new key for the rest and bans the old fingerprint, along with those of unapproved devices it brought in. Devices that were off at the time learn this from the others later; until then they still accept the removed one.

**Finding devices.** UDP port 47810, every 4 seconds, by broadcast and directly to devices already found. The packet is AES-256-GCM encrypted with a key derived from the shared one, always padded to the same size, with a fresh nonce. To anyone else it is noise that never repeats. A device with nothing paired sends nothing. Announcements older than 10 minutes get no answer, so a recording can't be used to find a device.

A device may add `kind` (laptop, desktop, phone, tablet) for its picture. Older versions ignore it.

**Same network only.** Before a connection is made or accepted, the other address must be inside a subnet of one of this device's own Wi-Fi or cable adapters. VPNs and mobile data never count.

**Connecting.** TCP. The listener sends 16 random bytes. The caller must answer with an HMAC of them under the shared key, or the connection closes before anything is shown. Then TLS 1.3 with certificates on both sides. The caller checks the fingerprint it expects. Each side proves it has the key, with an HMAC over both fingerprints, and they swap member lists.

**Sending.** Frames are a 4-byte big-endian length and JSON.

1. sender: `{files:[{name,size,time}], again, send}`, where `send` is its own id for this transfer
2. receiver: `{file, offset, tail}`, where to continue, with a SHA-256 of the last megabyte it has; or `{reason, need}`
3. sender: `{go, file, offset}`, with offset 0 if the tail doesn't match
4. the data in pieces of up to 256 KB, each with its length in front. A length of 0 means a `{reason}` frame follows
5. receiver: `{done}`, or `{reason}` at any time: cancelled, space, storage, duplicate

If the connection breaks without a reason, the sender waits up to 10 minutes for the device to return and carries on. The receiver keeps an unfinished file for a day. If only the final `{done}` was lost, the next offer is answered with "everything is here" instead of receiving it all again.

**Pairing.** Only while the pairing screen is open, a device announces what kind it is, in the open, with a one-time id. Names follow over the encrypted connection. The two connect over TLS. The caller commits to a random value before seeing the other's, then both show a 6-digit number made from both values and both certificates. A device in the middle gets one blind guess in a million. When both people confirm, the key is handed over.

**Updates.** Only when someone presses "Check for updates", the app fetches `update2.json` from the `downloads` branch on GitHub over HTTPS. It holds the version, and the size and SHA-256 of each one, signed with Ed25519. The files are on a branch named after the version. The public key is built into the app, and the secret one exists only on the owner's Mac. (`update.json` was signed with an earlier key and leads version 2.4 to 2.5.) The app refuses anything unsigned, changed, or not newer than itself. On Android the system also checks that the update has the same signing key as the installed app, and asks before installing.

**Keys at rest.** `identity.pem` and `devices.json` are encrypted with a key in Android's Keystore, or with Windows' DPAPI. On a Mac they are plain files with mode 600, because the Keychain would keep asking for a password. They never leave the device's own disk: they are kept out of Android backups, Time Machine and Windows roaming profiles. If the system can't unlock them, they are put aside and the device starts afresh.
