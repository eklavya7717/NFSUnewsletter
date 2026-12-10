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
