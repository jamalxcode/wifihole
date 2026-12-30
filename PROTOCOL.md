# How Wifihole talks

Everything stays on the local network. There is no server, and neither engine contains an internet address.

**Identity.** On first run each device makes its own P-256 key and a certificate whose only text is "wifihole". The certificate's SHA-256 is the device's fingerprint.

**Finding devices.** UDP port 47810, small JSON packets: `{app, v, type, name, os, port, fp}`.
`hello` is broadcast every 4 seconds while visible, and answered directly with `here`. Devices already found also get it directly. `bye` is sent when leaving. On start and on "Search again" every address of a small network (/22 or smaller) also gets a `hello`, for routers that drop broadcasts.

**Same network only.** Before a connection is made or accepted, the other address must be inside a subnet of one of this device's own Wi-Fi or cable adapters. VPNs and mobile data are never counted.

**Transfer.** TCP, TLS 1.3 only, certificates required on both sides. The sender checks that the receiver's fingerprint is the one it picked. Frames are a 4-byte big-endian length and JSON:

1. sender: `{v, name, os, commit, files:[{name,size}]}` where `commit` = SHA-256 of the sender's random 32 bytes
2. receiver: `{nonce}` or `{reason}`
3. sender: `{nonce}`, which must match `commit`
4. both show the 4-digit number: SHA-256(`wifihole-v1|senderFp|receiverFp|` + sender nonce + receiver nonce), first 4 bytes, mod 10000
5. receiver, after the person answers: `{accept:true}` or `{reason}`
6. sender: `{go:true}`, then the files' bytes back to back
7. receiver: `{done:true}`

The number detects a device in the middle: because of the commitment it gets one blind guess in 10,000, not a search.

Either side cancels by closing the connection. Partial files are deleted.
