package main

import (
	"encoding/hex"
	"encoding/json"
	"net"
	"strings"
	"testing"

	protocol "github.com/vladcuciureanu/betty/driver"
)

// sonyHost answers RFCOMM host calls: each read returns the next scripted
// reply, a frame or an error code.
type sonyHost struct {
	reads   []any // []byte frames or protocol.ErrorCode
	queries []string
}

func (h *sonyHost) serve(conn net.Conn) {
	decoder, encoder := json.NewDecoder(conn), json.NewEncoder(conn)
	for {
		var call protocol.Message
		if decoder.Decode(&call) != nil {
			return
		}
		reply := protocol.Message{Protocol: protocol.Version, Type: protocol.TypeHostResponse, ID: call.ID}
		var result any = map[string]any{}
		switch call.Method {
		case protocol.HostRFCOMMOpen:
			result = map[string]string{"channel_id": "c1"}
		case protocol.HostRFCOMMWrite:
			var p protocol.RFCOMMWriteParams
			_ = json.Unmarshal(call.Params, &p)
			data, _ := hex.DecodeString(p.Data)
			var stream sonyStream
			if frames, _ := stream.push(data); len(frames) == 1 && frames[0].DataType == sonyDataMDR {
				h.queries = append(h.queries, hex.EncodeToString(frames[0].Payload))
			}
			result = map[string]int{"written": len(data)}
		case protocol.HostRFCOMMRead:
			// Past the script, the device stays silent.
			var next any = protocol.CodeTimeout
			if len(h.reads) > 0 {
				next, h.reads = h.reads[0], h.reads[1:]
			}
			if code, ok := next.(protocol.ErrorCode); ok {
				reply.Error, reply.ErrorCode = "scripted failure", string(code)
			} else {
				result = map[string]string{"data": hex.EncodeToString(next.([]byte))}
			}
		}
		if reply.Error == "" {
			reply.Result, _ = json.Marshal(result)
		}
		if encoder.Encode(reply) != nil {
			return
		}
	}
}

// Earbuds may acknowledge the single battery query and then say nothing.
func TestSilenceMovesOnToTheEarbudBatteries(t *testing.T) {
	read := func(reads ...any) (sonyBattery, error) {
		driverSide, hostSide := net.Pipe()
		defer driverSide.Close()
		go (&sonyHost{reads: append([]any{encodeSonyFrame(sonyDataMDR, 0, []byte{0x01, 0x00, 0x00})}, reads...)}).serve(hostSide)
		return readSonyBattery(protocol.NewSession(driverSide, driverSide), "sony", protocolV2)
	}
	battery, err := read(protocol.CodeTimeout, encodeSonyFrame(sonyDataMDR, 1, []byte{0x23, 0x09, 80, 0, 70, 0}), encodeSonyFrame(sonyDataMDR, 0, []byte{0x23, 0x0a, 60, 0}))
	if err != nil || battery.Left == nil || battery.Right == nil || battery.Case == nil {
		t.Fatalf("battery=%+v err=%v", battery, err)
	}
	if _, err := read(); !protocol.IsCode(err, protocol.CodeTimeout) {
		t.Fatalf("a silent device: err=%v, want a timeout", err)
	}
}

func TestADroppedLinkEndsTheSonyBatteryReadWithItsCode(t *testing.T) {
	driverSide, hostSide := net.Pipe()
	defer driverSide.Close()
	host := &sonyHost{reads: []any{encodeSonyFrame(sonyDataMDR, 0, []byte{0x01, 0x00, 0x00}), protocol.CodeDeviceDisconnected}}
	go host.serve(hostSide)
	_, err := readSonyBattery(protocol.NewSession(driverSide, driverSide), "sony", protocolV2)
	if code, _ := protocol.CodeOf(err, protocol.CodeInternal); code != protocol.CodeDeviceDisconnected {
		t.Fatalf("err=%v code=%s", err, code)
	}
	if got := strings.Join(host.queries, ","); got != "0000,2200" {
		t.Fatalf("queries=%s; the driver went on after the link dropped", got)
	}
}
