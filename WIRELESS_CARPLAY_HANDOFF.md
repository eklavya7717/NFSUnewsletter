# Wireless CarPlay on Blaupunkt Key Largo 980 — full handoff for a fresh Claude Code session

**Mission:** get **wireless Apple CarPlay** working on a **Blaupunkt Key Largo 980** (Nowada/NWD
`K2501`) Android head unit, software-only, by bridging the stereo's Bluetooth module to the open-source
**[CarLink](https://github.com/F-e-n-y-x/CarLink)** app (which does CarPlay MFi auth in software).

> **To the new session:** you are running on the user's **Windows PC**. You have `adb` (root) to the
> head unit at `192.168.0.18:5555`, the pulled device binaries, a CarLink clone, and Go/NDK build
> tools. This doc is self-contained — read §1–§5 first, then execute §5→§9. The bridge is already
> written and compiles (§6, full source in the Appendix). Your **one** real task is filling the
> `ZLink5Codec` from the device's frame format (§5). A second AI (Gemini/Antigravity) is decoding that
> frame format in parallel — see §13 before driving the device.

---

## 1. Status — what is already PROVEN

| Fact | Evidence | Meaning |
|---|---|---|
| CarPlay works over **USB** today | CarLink log `CARPLAY connected on USB in 3748 ms` | Baseline good; wireless is the goal |
| gocsdk **will** connect the iPhone's CarPlay iAP2 **without an MFi chip** | After `setprop sys.nwd.support.carplay true` + stopping `z-link`: `CUR CARPLAY STATUS 1`, `send_carplay_connect` | The make-or-break passed: the module is a willing transport |
| CarLink does MFi **in software** | `DiPlayBootstrap.ensure()` installs `offline-mfi/{identity.pk8,certificate.p7b}`, `MfiTarget.LOCAL` (DIPLAY.md:113-116) | The **missing hardware MFi IC does NOT matter** if CarLink drives the session |
| This unit carries CarPlay as **ZLink 5.0 framed packets** on `/dev/socket/zj_bt_socket` | gocsdk `cur zj 5.0`, `send_zj50carplay_data`, `message_head` | CarLink has no route for this exact framing → we bridge it |

**Conclusion:** the only thing standing between here and wireless CarPlay is a small **protocol bridge**
on the device that translates CarLink's ZBT protobuf (TCP `127.0.0.1:3152`) ↔ gocsdk's ZLink5 frames
(`/dev/socket/zj_bt_socket`). The bridge is written; it needs the ZLink5 frame format filled in.

---

## 2. The device (Key Largo 980 / Nowada K2501)

- Android 10 (API 29), model `K2501`, `ro.board.platform=mercury`, `ro.hardware=sun50iw9p1` (Allwinner),
  **ABI `armeabi-v7a` (32-bit)**, ~1993 MB RAM, Mali-G31, 1024×600.
- **ADB is root** (`uid=0`, `context=u:r:su:s0`), **SELinux Permissive**. Connect: `adb connect 192.168.0.18:5555`.
- BT module: **Realtek RTL8761**, daemon `/system/bin/gocsdk_8761 /dev/ttyS1 1500000` (root).
  - Owns sockets `/dev/socket/{goc_control,goc_data,goc_spp,zj_bt_socket}` and PTYs
    `/dev/goc_serial -> /dev/pts/0`, **`/dev/zj_bt_serial -> /dev/pts/1`**. `/sys/devices/virtual/misc/zjinnova_iap2` exists.
  - TCP `127.0.0.1:3152` is **CLOSED** (no stock ZBT TCP daemon — this unit uses the Unix socket).
- Key props: `sys.nwd.support.carplay=false` and `sys.nwd.mfi.status=false` (no hardware MFi IC —
  `mfi_det` found none). `persist.bt.gocsdk=1`. `rw.zlink.bt.name=Key Largo 980`, `rw.zlink.channel=nuoweida`.
  `rw.zlink.bt.type`/`rw.zj.bt.type`/`sys.fyt.bluetooth_type` all **unset**.
- Android's own `BluetoothSocket` is **phantom** (a connect to a non-existent service "succeeds" in ~2 ms)
  — that is why plain wireless over Android BT fails; real BT is the module.
- Installed: `com.carlink.app` **v1.0.15** (update to v1.0.18), `net.easyconn`, `com.bt.bc03`, `com.nwd.*`.
  No `com.zjinnova.zlink` APK, but ZLink native libs are in `/system/lib/`.
- `init.sun50iw9p1.rc`: `on property:sys.nwd.support.carplay=true` launches `z-link5.sh` (USB-gadget
  CarPlay). We set the prop **true** (to unlock gocsdk's BT CarPlay) but **kill z-link** so it does not
  grab USB — we want gocsdk's *Bluetooth* transport only.

---

## 3. Architecture

```
iPhone ──Bluetooth── gocsdk_8761 ──(ZLink5 frames)── [carplay-bridge] ──(ZBT protobuf)── CarLink v1.0.18
                                    /dev/socket/zj_bt_socket        127.0.0.1:3152        (MFi in software)
```

- CarLink sees a listener on `:3152` → classifies the stereo **`ZLINK_DAEMON`** → runs its
  `ZbtIap2Link` **CarPlay** route (`vendor/diplay/.../transport/ZbtIap2Link.kt`).
- The bridge answers CarLink's ZBT protobuf and forwards the **raw iAP2 RFCOMM bytes** to/from gocsdk's
  ZLink5 socket. CarLink performs iAP2 identification + **MFi auth in software**; the module is a pipe.

Why not the simpler doors:
- **AT# / `/dev/rf_serial` (FYT route):** gocsdk on *this* unit uses ZLink5 socket framing for CarPlay,
  not the AT# text protocol — so the FYT route does not apply here.
- **CarLink's existing `ZJ_SOCKET` route:** it is **Android-Auto-only** and treats the socket as raw
  (no framing). CarPlay needs the ZLink5 framing, which only the bridge supplies.

---

## 4. Why each piece is needed (don't skip)

1. **Unlock gocsdk CarPlay:** gocsdk rejects CarPlay commands while `sys.nwd.support.carplay=false`
   (`cur carplay limit, so return`). Set it `true`; immediately kill `z-link5.sh`/`z-link` so the USB
   gadget path does not take over. gocsdk stays up and now relays CarPlay iAP2 over Bluetooth.
2. **Bridge → `:3152`:** makes CarLink classify `ZLINK_DAEMON` and use its CarPlay ZBT route.
3. **Defeat the `LIKELY_FALSE_POSITIVE` trap:** `classify()` returns `LIKELY_FALSE_POSITIVE` when a
   known phone is bonded to Android's (phantom) adapter **and** the adapter reports a real address —
   and that verdict is checked *before* any module type, so CarLink would still pick fake Android BT.
   Fix in v1.0.18: **Settings › Connection › "Always use the stereo's Bluetooth"** (remaps to
   `moduleOnly`), or forget the iPhone from Android's own Bluetooth so it is not bonded there.

---

## 5. THE ONE TASK — fill `ZLink5Codec` from the frame format

The bridge's only gap is `carplay-bridge/zlink5_codec.go`. Decode the ZLink5 CarPlay framing on
`/dev/socket/zj_bt_socket` (from `gocsdk_8761` / `libzjL10001.so`, and/or a live capture) and implement
four things:

1. **`message_head` layout:** sync/magic bytes; length field (offset, width, endianness); type/opcode
   field (offset, width); any sequence/checksum. (How do you find each frame's boundary?)
2. **Opcodes** for: *start/enable CarPlay*, *iAP2 data* (`send_zj50carplay_data`), *phone-connected*
   (`send_zj50_carplay_connected`), *disconnect/closed*.
3. **Open handshake:** the exact frame(s) a client sends after connecting the socket to begin CarPlay
   (the `cur zj 5.0` CarPlay enable), and what the daemon emits when the iPhone's iAP2 channel is up.
4. **Phone identity:** whether a frame carries the iPhone's MAC/name (for CarLink's `LINK_INFO2`).

Then implement `StartCarPlay` / `ReadEvent` / `WriteData` / `ModuleMac` accordingly (stub + expected
shape are in the file).

**How to get the format (root adb):**
```sh
# Static: pull from the binaries you already have
strings -a libzjL10001.so | grep -iE 'AT#|zbt|carplay|rfcomm|iap2|message_head|zj.?50|head'
# Disassemble the senders/parsers (ghidra/radare2/objdump):
#   gocsdk_8761: send_zj50carplay_data, send_zj50_carplay_connected, on_zj_socket_connected
#   libzjL10001.so: hu_BT_pthread socket protocol, message_head, zbt framing
# Live: observe the socket while stock CarPlay runs (after setprop carplay true), e.g. a root
# LD_PRELOAD or strace on the socket fd, or tee the Unix socket, to capture real frames.
```

> A second agent (Gemini) is decoding exactly this. **Get its `message_head`/opcode findings and use
> them — do not re-derive from scratch if they are available.** See §13.

---

## 6. The bridge code (written, compiles)

Location in this repo: `carplay-bridge/` — `main.go` (complete ZBT `:3152` side), `zlink5_codec.go`
(the stub to fill), `go.mod`. Full source is in the **Appendix** if the repo is not checked out.

Build (static binary for the unit):
```sh
cd carplay-bridge
GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=0 go build -ldflags="-s -w" -o carplay-bridge-arm .
file carplay-bridge-arm   # => ELF 32-bit ARM, statically linked
```
(No NDK needed — pure-Go static binary runs on Android arm. Verified: builds clean, 2.1 MB stripped.)

---

## 7. Device setup recipe (root adb)

```sh
adb connect 192.168.0.18:5555
# 1) Unlock gocsdk CarPlay transport; stop the USB-gadget mirror so it doesn't grab CarPlay:
adb shell su -c 'setprop sys.nwd.support.carplay true'
adb shell su -c 'pkill -f z-link5.sh; pkill -f "z-link -c"'
adb shell su -c 'stop gocsdk_8761; start gocsdk_8761'    # re-read the prop; watch it re-init
# 2) Push + run the bridge:
adb push carplay-bridge/carplay-bridge-arm /data/local/tmp/
adb shell su -c 'chmod 755 /data/local/tmp/carplay-bridge-arm'
adb shell su -c '/data/local/tmp/carplay-bridge-arm &'   # listens on 127.0.0.1:3152
# 3) Update CarLink to v1.0.18 and enable the module route + defeat the false-positive:
#    Settings › Connection › "Always use the stereo's Bluetooth" = ON   (or forget iPhone from Android BT)
# 4) Pair the iPhone to the STEREO's Bluetooth, relaunch CarLink, tap Connect.
```
Notes: `sys.nwd.support.carplay` is non-persistent (resets on reboot) — re-apply after any reboot. The
probe runs once per CarLink launch — fully relaunch CarLink after changes.

---

## 8. End-to-end test & what "green" looks like

```sh
adb shell su -c 'logcat -c; logcat -s nwdbt:V'          # device/module log
# bridge log prints to its stdout/stderr: INIT_INFO, LINK_INFO2, RFCOMM counts
```
Green:
- bridge: `CarLink connected`, `<- REQUEST_INIT enable_type=1`, `-> INIT_INFO`, then `-> LINK_INFO2 iPhone up`.
- `nwdbt`: `[SV]carplay rfcomm open success`, `[SI]rfcomm data in …` with iAP2 bytes (start `FF 5A …`),
  **no MFi-IC error**.
- CarLink Home leaves "Connecting" and CarPlay projects.

If CarLink logs `the stereo's Bluetooth module did not answer` → the bridge didn't send `INIT_INFO`
within 3 s (check it's running / socket opened). If data flows but CarPlay never authenticates → check
CarLink is the **official v1.0.18 release** (software MFi present), not a source build.

---

## 9. If the ZLink5 framing turns out to differ from CarPlay-data assumptions

The bridge isolates all framing in `ZLink5Codec`. If `send_zj50carplay_data` wraps iAP2 with a header
the first implementation gets wrong, you will see garbage in `[SI]` or CarLink dropping the link —
iterate only on `zlink5_codec.go`, the `:3152` side never changes.

---

## 10. Fallbacks & upstreaming

- **Fallback that always works now:** USB cable → full CarPlay.
- **Upstream (durable):** once the ZLink5 CarPlay route works, contribute it to
  [F-e-n-y-x/CarLink](https://github.com/F-e-n-y-x/CarLink/issues/new/choose) as a new `ModuleIap2Link`
  over `/dev/socket/zj_bt_socket` (so a signed release carries it with MFi — no bridge needed long-term).
  Include the Diagnostics probe + the decoded frame spec.

---

## 11. File inventory

On the PC (from the prior Gemini session):
- `...\scratch\keylargo\gocsdk_8761`, `libzjL10001.so`, `libzlink_core.so`, `libzlink.so`, `BC03BTService.apk`
- `...\scratch\CarLink` — `F-e-n-y-x/CarLink` clone (also at `main`/`63b1de5`, release v1.0.18)

In this repo (`eklavya7717/NFSUnewsletter`, branch `claude/wireless-carplay-stereo-uidv8j`):
- `carplay-bridge/` — the bridge (this doc's Appendix has the source)
- `CARLINK_SETUP_GUIDE.md`, `CARLINK_WIRELESS_MODULE_PORT.md`, `CHAT_TRANSCRIPT.md` — earlier context

---

## 12. CarLink `:3152` ZBT protocol reference (exact — already implemented in the bridge)

Frame = 16-byte big-endian header + body. Header: `magic=0x0000FFFF`(0), `version=0x00000101`(4),
`msgId`(8), `bodyLen`(12). Body = proto2 scalar fields (`tag = field<<3 | wiretype`; wiretype 0=varint,
2=length-delimited string). Messages (from `ZbtIap2Link.kt` + DiAuto `ZbtMessages.kt`):

| msgId | name | dir | fields |
|---|---|---|---|
| `0x101` | REQUEST_INIT | CarLink→bridge | `1:id=1, 2:enable_type` (CarPlay guess `1`) |
| `0x102` | INIT_INFO | bridge→CarLink | `2:vendor_uuid, 3:local_bt_name, 4:local_mac_address` (CarLink reads `4`) |
| `0x105` | RFCOMM_DATA | both | body = raw iAP2 RFCOMM bytes |
| `0x10C` | LINK_INFO2 | bridge→CarLink | `2:phone_type(≠1), 3:is_connect=1, 7:phone_mac, 8:phone_name` |
| `0x114` | REQUEST_RECONN | CarLink→bridge | `1:id, 2:is_bt_enable=1, 3:enable_type` |

CarLink declares the iPhone "present" on a `LINK_INFO2` with `varint[3]==1 && varint[2]!=1`. It must get
`INIT_INFO` within ~3 s of connecting or it reports "module did not answer". `enable_type`: AA=2, CarPlay
is CarLink's hypothesis `1` — if gocsdk's ZLink5 CarPlay enable differs, that lives in the codec, not here.

---

## 13. Coordination with the other agent (Gemini/Antigravity)

Gemini is decoding the ZLink5 frame format and driving the live device in parallel. **Only one agent
drives the device at a time** — `sys.nwd.support.carplay`, killing `z-link`, and restarting
`gocsdk_8761` are global state; concurrent pokes make the logs lie. Before you touch the device, confirm
Gemini is idle. Reuse Gemini's `message_head`/opcode findings for §5 rather than re-deriving. Lanes:
Gemini = frame decode + device; you (this session) = fill `ZLink5Codec`, build, deploy, test.

---

## Appendix A — `carplay-bridge/main.go`

```go
// carplay-bridge: makes CarLink's wireless-CarPlay ZBT route work on a Blaupunkt Key Largo 980
// (Nowada K2501) whose gocsdk_8761 Bluetooth daemon carries CarPlay as ZLink 5.0 framed packets on
// the Unix socket /dev/socket/zj_bt_socket.
//
//	iPhone ──BT── gocsdk_8761 ──(ZLink5 frames, /dev/socket/zj_bt_socket)── [THIS BRIDGE] ──(ZBT
//	protobuf, 127.0.0.1:3152)── CarLink v1.0.18  (CarLink does MFi in software)
//
// CarLink connects to 127.0.0.1:3152 as a ZLINK_DAEMON client (its vendor/diplay ZbtIap2Link). This
// bridge is the daemon. The ZBT side below is COMPLETE and matches ZbtIap2Link exactly. The only
// gap is the ZLink5Codec (see zlink5_codec.go) — fill it from the frame format decoded off the
// device/binaries.
//
// Build (static, runs on the unit's armeabi-v7a Android 10):
//
//	GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=0 go build -ldflags="-s -w" -o carplay-bridge .
//
// Run on the device (as root), after unlocking gocsdk CarPlay:
//
//	adb push carplay-bridge /data/local/tmp/ && adb shell su -c 'chmod 755 /data/local/tmp/carplay-bridge'
//	adb shell su -c '/data/local/tmp/carplay-bridge'   # listens on 127.0.0.1:3152
package main

import (
	"bufio"
	"encoding/binary"
	"io"
	"log"
	"net"
	"sync"
	"time"
)

// ---- CarLink ZBT wire protocol (vendor/diplay .../transport/ZbtIap2Link.kt) -------------------

const (
	magic      = 0x0000FFFF
	version    = 0x00000101
	headerSize = 16

	msgRequestInit   = 0x101 // CarLink -> us: {1:id=1, 2:enable_type}
	msgInitInfo      = 0x102 // us -> CarLink: {2:vendor_uuid, 3:local_bt_name, 4:local_mac_address}
	msgRfcommData    = 0x105 // both ways: body = raw iAP2 RFCOMM bytes
	msgLinkInfo2     = 0x10C // us -> CarLink: {2:phone_type, 3:is_connect, 7:phone_mac, 8:phone_name}
	msgRequestReconn = 0x114 // CarLink -> us: {1:id, 2:is_bt_enable, 3:enable_type}

	phoneTypeAndroidAuto = 1 // CarLink ignores a LinkInfo2 whose phone_type == 1 (that is an Android phone)
	phoneTypeCarPlay     = 2 // any value != 1 marks the iPhone link

	listenAddr = "127.0.0.1:3152"
	socketPath = "/dev/socket/zj_bt_socket"
)

func writeFrame(w io.Writer, msgID int, body []byte) error {
	h := make([]byte, headerSize)
	binary.BigEndian.PutUint32(h[0:], magic)
	binary.BigEndian.PutUint32(h[4:], version)
	binary.BigEndian.PutUint32(h[8:], uint32(msgID))
	binary.BigEndian.PutUint32(h[12:], uint32(len(body)))
	if _, err := w.Write(h); err != nil {
		return err
	}
	_, err := w.Write(body)
	return err
}

// readFrame reads one ZBT frame; returns msgID and body.
func readFrame(r io.Reader) (int, []byte, error) {
	h := make([]byte, headerSize)
	if _, err := io.ReadFull(r, h); err != nil {
		return 0, nil, err
	}
	if binary.BigEndian.Uint32(h[0:]) != magic {
		return 0, nil, io.ErrUnexpectedEOF
	}
	msgID := int(binary.BigEndian.Uint32(h[8:]))
	n := binary.BigEndian.Uint32(h[12:])
	body := make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		return 0, nil, err
	}
	return msgID, body, nil
}

// ---- proto2 scalar encode/decode (varint fields + length-delimited strings) -------------------

func putUvarint(v uint64) []byte {
	buf := make([]byte, 0, 10)
	for {
		b := byte(v & 0x7F)
		v >>= 7
		if v != 0 {
			b |= 0x80
		}
		buf = append(buf, b)
		if v == 0 {
			return buf
		}
	}
}

func fieldVarint(field int, val uint64) []byte {
	out := putUvarint(uint64(field)<<3 | 0)
	return append(out, putUvarint(val)...)
}

func fieldString(field int, s string) []byte {
	out := putUvarint(uint64(field)<<3 | 2)
	out = append(out, putUvarint(uint64(len(s)))...)
	return append(out, []byte(s)...)
}

type fields struct {
	varints map[int]uint64
	strings map[int]string
}

func parseFields(body []byte) fields {
	f := fields{varints: map[int]uint64{}, strings: map[int]string{}}
	i := 0
	readV := func() (uint64, bool) {
		var result uint64
		var shift uint
		for i < len(body) && shift <= 63 {
			b := body[i]
			i++
			result |= uint64(b&0x7F) << shift
			if b&0x80 == 0 {
				return result, true
			}
			shift += 7
		}
		return 0, false
	}
	for i < len(body) {
		tag, ok := readV()
		if !ok {
			break
		}
		field := int(tag >> 3)
		switch tag & 7 {
		case 0:
			v, ok := readV()
			if !ok {
				return f
			}
			f.varints[field] = v
		case 2:
			n, ok := readV()
			if !ok || int(n) > len(body)-i {
				return f
			}
			f.strings[field] = string(body[i : i+int(n)])
			i += int(n)
		default:
			return f
		}
	}
	return f
}

// ---- bridge session ----------------------------------------------------------------------------

func handle(carlink net.Conn, codec ZLink5Codec) {
	defer carlink.Close()
	log.Printf("CarLink connected from %s", carlink.RemoteAddr())

	sock, err := net.Dial("unix", socketPath)
	if err != nil {
		log.Printf("cannot open %s: %v", socketPath, err)
		return
	}
	defer sock.Close()
	sockR := bufio.NewReader(sock)

	var once sync.Once
	sentInit := func() {
		once.Do(func() {
			mac := codec.ModuleMac()
			if mac == "" {
				mac = "000000000000"
			}
			_ = writeFrame(carlink, msgInitInfo, fieldString(4, mac))
			log.Printf("-> CarLink INIT_INFO module_mac=%s", mac)
		})
	}

	// Ask the module to start CarPlay.
	if err := codec.StartCarPlay(sock); err != nil {
		log.Printf("StartCarPlay: %v", err)
		return
	}

	done := make(chan struct{})
	var closeOnce sync.Once
	stop := func() { closeOnce.Do(func() { close(done) }) }

	// CarLink -> module: forward RFCOMM_DATA (iAP2 bytes) to the ZLink5 socket.
	go func() {
		defer stop()
		for {
			id, body, err := readFrame(carlink)
			if err != nil {
				log.Printf("CarLink read: %v", err)
				return
			}
			switch id {
			case msgRequestInit:
				f := parseFields(body)
				log.Printf("<- CarLink REQUEST_INIT enable_type=%d", f.varints[2])
				sentInit()
			case msgRequestReconn:
				f := parseFields(body)
				log.Printf("<- CarLink REQUEST_RECONN enable_type=%d", f.varints[3])
			case msgRfcommData:
				if err := codec.WriteData(sock, body); err != nil {
					log.Printf("WriteData: %v", err)
					return
				}
			}
		}
	}()

	// module -> CarLink: translate ZLink5 events into INIT_INFO / LINK_INFO2 / RFCOMM_DATA.
	go func() {
		defer stop()
		for {
			ev, err := codec.ReadEvent(sockR)
			if err != nil {
				log.Printf("ReadEvent: %v", err)
				return
			}
			switch ev.Kind {
			case EventPhoneUp:
				sentInit()
				body := fieldVarint(2, phoneTypeCarPlay)
				body = append(body, fieldVarint(3, 1)...) // is_connect = 1
				body = append(body, fieldString(7, ev.Mac)...)
				body = append(body, fieldString(8, ev.Name)...)
				_ = writeFrame(carlink, msgLinkInfo2, body)
				log.Printf("-> CarLink LINK_INFO2 iPhone up mac=%s name=%q", ev.Mac, ev.Name)
			case EventData:
				_ = writeFrame(carlink, msgRfcommData, ev.Data)
			case EventClosed:
				log.Printf("module reports channel closed")
				return
			}
		}
	}()

	// INIT_INFO must reach CarLink within its 3s answer window even if it is slow to REQUEST_INIT.
	go func() {
		time.Sleep(500 * time.Millisecond)
		sentInit()
	}()

	<-done
}

func main() {
	codec := NewZLink5Codec()
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		log.Fatalf("listen %s: %v", listenAddr, err)
	}
	log.Printf("carplay-bridge listening on %s, module socket %s", listenAddr, socketPath)
	for {
		c, err := ln.Accept()
		if err != nil {
			log.Printf("accept: %v", err)
			continue
		}
		go handle(c, codec)
	}
}
```

## Appendix B — `carplay-bridge/zlink5_codec.go`

```go
// ZLink5Codec — the ONE part to fill from the ZLink 5.0 frame format that gocsdk_8761 speaks on
// /dev/socket/zj_bt_socket (symbols seen in the binaries: `message_head`, `send_zj50carplay_data`,
// `send_zj50_carplay_connected`, `cur zj 5.0`). Everything in main.go is already correct.
//
// Fill the four things from the decoded frame format:
//  1. frame header (message_head): sync/magic, length field (offset,width,endianness), type/opcode
//  2. opcodes: start/enable CarPlay, iAP2 data, phone-connected, disconnect
//  3. StartCarPlay: the frame(s) the client must send after connecting to begin CarPlay
//  4. phone identity (mac/name), if a frame carries it
package main

import (
	"bufio"
	"fmt"
	"io"
)

const (
	EventPhoneUp = iota // iPhone's iAP2 channel is up (fill Mac/Name if available)
	EventData           // iAP2 RFCOMM bytes arrived from the iPhone (fill Data)
	EventClosed         // the module closed the CarPlay channel
)

type Event struct {
	Kind int
	Mac  string // colon-less or colon MAC; main.go passes it straight into LINK_INFO2
	Name string
	Data []byte
}

type ZLink5Codec interface {
	// StartCarPlay sends whatever frame(s) begin CarPlay after the socket is connected (item 3).
	StartCarPlay(w io.Writer) error
	// ReadEvent reads exactly one ZLink5 frame and returns it as an Event (items 1,2,4).
	ReadEvent(r *bufio.Reader) (Event, error)
	// WriteData wraps iAP2 RFCOMM bytes in a ZLink5 data frame and writes it (items 1,2).
	WriteData(w io.Writer, iap2 []byte) error
	// ModuleMac is the stereo module's BT MAC if the handshake reveals it (else "").
	ModuleMac() string
}

func NewZLink5Codec() ZLink5Codec { return &zlink5{} }

// zlink5 is a STUB. Replace the bodies using the decoded frame format.
//
// Expected shape (confirm against gocsdk_8761 / libzjL10001.so):
//
//	message_head := <sync?> <u16/u32 length> <u16 opcode> [seq] ... payload ...
//	StartCarPlay  -> write frame{opcode = <enable/connect carplay>}
//	iAP2 out      -> write frame{opcode = <send_zj50carplay_data>, payload = iap2}
//	frame in with opcode == <carplay_connected> -> EventPhoneUp{Mac,Name from payload}
//	frame in with opcode == <carplay_data>       -> EventData{payload}
//	frame in with opcode == <carplay_closed>     -> EventClosed
type zlink5 struct {
	moduleMac string
}

func (z *zlink5) StartCarPlay(w io.Writer) error {
	return fmt.Errorf("ZLink5Codec.StartCarPlay: TODO fill from frame spec")
}

func (z *zlink5) ReadEvent(r *bufio.Reader) (Event, error) {
	return Event{}, fmt.Errorf("ZLink5Codec.ReadEvent: TODO fill from frame spec")
}

func (z *zlink5) WriteData(w io.Writer, iap2 []byte) error {
	return fmt.Errorf("ZLink5Codec.WriteData: TODO fill from frame spec")
}

func (z *zlink5) ModuleMac() string { return z.moduleMac }
```

## Appendix C — `carplay-bridge/go.mod`

```
module carplay-bridge

go 1.24
```
