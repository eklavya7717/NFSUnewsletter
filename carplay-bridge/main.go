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
