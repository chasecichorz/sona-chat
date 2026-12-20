package gumble

import (
	"net"
	"testing"
	"time"

	"git.stormux.org/storm/barnard/gumble/gumble/MumbleProto"
	"google.golang.org/protobuf/proto"
)

func TestUDPResyncWaitsForSustainedDecryptFailure(t *testing.T) {
	now := time.Now()
	client := &Client{udpLastGood: now.Add(-4 * time.Second)}

	client.requestUDPResync(now)

	if !client.udpLastRequest.IsZero() {
		t.Fatal("UDP resync was requested before five seconds without a good packet")
	}
}

func TestUDPResyncRequestUsesEmptyCryptSetup(t *testing.T) {
	local, remote := net.Pipe()
	defer local.Close()
	defer remote.Close()
	now := time.Now()
	client := &Client{
		Conn:        NewConn(local),
		udpLastGood: now.Add(-6 * time.Second),
	}
	received := make(chan struct {
		packetType uint16
		data       []byte
		err        error
	}, 1)
	go func() {
		packetType, data, err := NewConn(remote).ReadPacket()
		received <- struct {
			packetType uint16
			data       []byte
			err        error
		}{packetType, data, err}
	}()

	client.requestUDPResync(now)
	packet := <-received
	if packet.err != nil {
		t.Fatal(packet.err)
	}
	if packet.packetType != 15 || len(packet.data) != 0 {
		t.Fatalf("resync packet: type=%d data=%x; want empty CryptSetup", packet.packetType, packet.data)
	}
	if !client.udpLastRequest.Equal(now) {
		t.Fatalf("last request = %v; want %v", client.udpLastRequest, now)
	}

	client.requestUDPResync(now.Add(time.Second))
	if !client.udpLastRequest.Equal(now) {
		t.Fatal("rate-limited resync changed the last-request time")
	}
}

func TestCryptSetupServerNonceResynchronizesInboundUDP(t *testing.T) {
	key := make([]byte, 16)
	clientNonce := make([]byte, 16)
	serverNonce := make([]byte, 16)
	serverNonce[0] = 7
	client := &Client{}
	if err := client.setUDP15Crypto(key, clientNonce, make([]byte, 16)); err != nil {
		t.Fatal(err)
	}
	client.udpLastRequest = time.Now()
	data, err := proto.Marshal(&MumbleProto.CryptSetup{ServerNonce: serverNonce})
	if err != nil {
		t.Fatal(err)
	}

	if err := client.handleCryptSetup(data); err != nil {
		t.Fatal(err)
	}

	client.udpCryptoIn.mu.Lock()
	gotNonce := client.udpCryptoIn.decryptIV
	client.udpCryptoIn.mu.Unlock()
	if gotNonce != [16]byte{7} {
		t.Fatalf("inbound nonce = %x; want %x", gotNonce, serverNonce)
	}
	if !client.udpLastRequest.IsZero() {
		t.Fatal("successful resync did not clear the request timer")
	}
}

func TestEmptyCryptSetupReturnsCurrentClientNonce(t *testing.T) {
	local, remote := net.Pipe()
	defer local.Close()
	defer remote.Close()
	key := make([]byte, 16)
	clientNonce := make([]byte, 16)
	clientNonce[0] = 9
	client := &Client{Conn: NewConn(local)}
	if err := client.cryptOut.setup(key, clientNonce); err != nil {
		t.Fatal(err)
	}
	if err := client.setUDP15Crypto(key, clientNonce, make([]byte, 16)); err != nil {
		t.Fatal(err)
	}
	received := make(chan struct {
		packetType uint16
		data       []byte
		err        error
	}, 1)
	go func() {
		packetType, data, err := NewConn(remote).ReadPacket()
		received <- struct {
			packetType uint16
			data       []byte
			err        error
		}{packetType, data, err}
	}()

	if err := client.handleCryptSetup(nil); err != nil {
		t.Fatal(err)
	}
	packet := <-received
	if packet.err != nil {
		t.Fatal(packet.err)
	}
	var response MumbleProto.CryptSetup
	if err := proto.Unmarshal(packet.data, &response); err != nil {
		t.Fatal(err)
	}
	if packet.packetType != 15 || string(response.ClientNonce) != string(clientNonce) {
		t.Fatalf("resync response: type=%d nonce=%x; want type=15 nonce=%x",
			packet.packetType, response.ClientNonce, clientNonce)
	}
}
