# How Wifihole talks (version 3)

Everything stays on the local network. There is no server, and the engine contains no internet address. The one exception is the update check, described below.

**Identity.** Each device makes its own P-256 key and a certificate whose only text is "wifihole". The certificate's SHA-256 is the device's id. Only paired devices ever see it.

**One key for each pair.** No key is shared by all devices, and none is ever sent. Each device keeps the certificates of the others. Two devices work out the key for the pair from their own private key and the other's public one (ECDH, then HMAC-SHA-256 over both ids). It exists only in memory. Everything below is derived from it.

**Finding devices.** Each pair has its own ports, one per day, worked out from the pair's key. A device listens on those of yesterday, today and tomorrow, because clocks differ. Announcements are AES-256-GCM encrypted for one other device, with a random length and a fresh nonce. A device speaks every 4 seconds for half a minute after it starts, changes networks or looks for somebody, and about every 30 seconds otherwise. It broadcasts only while a device is missing, and speaks directly to those it knows. Announcements older than 10 minutes get no answer, so a recording can't be used to find a device. The announcement also carries the port for connections, which is new each time the app starts, and a short digest of the news the device has.

**Same network only.** Before a connection is made or accepted, the other address must be inside a subnet of one of this device's own Wi-Fi or cable adapters. VPNs and mobile data never count.

**Connecting.** TCP. The listener sends 16 random bytes. The caller must answer with an HMAC of them under the pair's key, or the connection closes before anything is shown. The answer tells the listener which device it is. Then TLS 1.3 with certificates on both sides, and each checks that it is exactly the expected one. They swap news: the certificates of their approved devices, and the ids of those they removed.

**News needs a yes.** A device that is only known from news is listed and nothing more: nothing is sent to it or taken from it until someone approves it here (reason `unapproved`). A removal on another device pauses the device here and asks. Nothing said by an unapproved or paused device counts. Answers are private to each device. The first device paired by hand is trusted for the devices it brings along at that moment. Removing a device here shuts it out at once, along with any unapproved ones it brought in.

**Sending.** Frames are a 4-byte big-endian length and JSON.

1. sender: `{files:[{name,size,time}], again, send}`, where `send` is its own id for this transfer
2. receiver: `{file, offset, tail}`, where to continue, with a SHA-256 of the last megabyte it has; or `{reason, need}`
3. sender: `{go, file, offset}`, with offset 0 if the tail doesn't match
4. the data in pieces of up to 256 KB, each with its length in front. A length of 0 means a `{reason}` frame follows
5. receiver: `{done}`, or `{reason}` at any time: cancelled, space, storage, duplicate

If the connection breaks without a reason, the sender waits up to 10 minutes for the device to return and carries on. The receiver keeps an unfinished file for a day. If only the final `{done}` was lost, the next offer is answered with "everything is here" instead of receiving it all again.

**Pairing.** Only while the pairing screen is open, a device uses the fixed UDP port 47810 and announces what kind it is, in the open, with a one-time id. Names follow over the encrypted connection. The two connect over TLS. The caller commits to a random value before seeing the other's, then both show a 6-digit number made from both values and both certificates. A device in the middle gets one blind guess in a million. When both people confirm, each keeps the other's certificate and hears its news.

**Updates.** Only when someone presses "Check for updates", the app fetches `update2.json` from the `downloads` branch on GitHub over HTTPS. It holds the version, and the size and SHA-256 of each one, signed with Ed25519. The files are on a branch named after the version. The public key is built into the app, and the secret one exists only on the owner's Mac. (`update.json` was signed with an earlier key and leads version 2.4 to 2.5.) The app refuses anything unsigned, changed, or not newer than itself. On Android the system also checks that the update has the same signing key as the installed app, and asks before installing.

**Keys at rest.** The private key (`me.pem`) and the list of devices (`book.json`) are encrypted with a key that the device's own hardware keeps: the Secure Enclave on a Mac, the TPM and DPAPI on Windows, and the Keystore on Android, in a separate security chip if there is one. A computer without that hardware uses what it has: DPAPI alone on Windows, or a file with mode 600 on an old Mac. None of them asks for a password. The files never leave the device's own disk: they are kept out of Android backups, Time Machine and Windows roaming profiles. If they can't be unlocked, they are put aside and the device starts afresh.

**Lock.** Optional. Android's fingerprint, face or PIN; Touch ID or the login password on a Mac; Windows Hello. On computers the program itself refuses everything while locked, not just the window. Files still arrive.
