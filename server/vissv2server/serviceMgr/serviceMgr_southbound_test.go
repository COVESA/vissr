/**
* (C) 2026 Ford Motor Company
*
* All files and artifacts in the repository at https://github.com/covesa/vissr
* are licensed under the provisions of the license provided by the LICENSE
* file in this repository.
*
* ----------------------------------------------------------------------------
*
* Tests of the server side of the southbound API (viss-southbound-api), sections 5-7.
**/
package serviceMgr

import (
	"bufio"
	"net"
	"strconv"
	"testing"
	"time"
)

// pipeFeeder registers a feeder that is the other end of an in-memory connection, and returns
// a channel with the lines that the server writes to it.
func pipeFeeder(t *testing.T) chan string {
	t.Helper()
	resetFeederGlobals()
	server, feeder := net.Pipe()
	t.Cleanup(func() { server.Close(); feeder.Close() })
	feederRegList = []FeederRegElem{{Name: "f", InfoType: "Data", Conn: server, ChannelIndex: -1}}
	lines := make(chan string, 64)
	go func() {
		sc := bufio.NewScanner(feeder)
		for sc.Scan() {
			lines <- sc.Text()
		}
	}()
	return lines
}

func nextLine(lines chan string) string {
	select {
	case l := <-lines:
		return l
	case <-time.After(150 * time.Millisecond):
		return ""
	}
}

func subscribeMsg(id int, path string) string {
	return `{"action": "subscribe", "variant": "change", "path": ["` + path + `"], "subscriptionId": "` + strconv.Itoa(id) + `"}`
}

// D2: a subscription whose paths all already have triggers must not give the feeders an empty,
// invalid, subscribe message.
func TestSubscribe_NoNewPathsSendsNothingToTheFeeders(t *testing.T) {
	lines := pipeFeeder(t)
	notif, count := "not-verified", 0
	cl := make(chan string, 8)
	handleToFeederMessage(subscribeMsg(1, "Vehicle.Speed"), cl, &notif, &count)
	if got := nextLine(lines); got != `{"action": "subscribe", "path":["Vehicle.Speed"]}` {
		t.Fatalf("first subscribe: got %q", got)
	}
	handleToFeederMessage(subscribeMsg(2, "Vehicle.Speed"), cl, &notif, &count)
	if got := nextLine(lines); got != "" {
		t.Errorf("a subscription without new paths gave the feeder %q", got)
	}
	if count != 1 {
		t.Errorf("a subscribe message that was not sent was counted: count=%d", count)
	}
}

// D3: the feeders only get the documented form of the subscribe message, also when the server
// has concluded that triggers are not supported.
func TestSubscribe_FeedersNeverGetTheInternalForm(t *testing.T) {
	lines := pipeFeeder(t)
	notif, count := "not-verified", 0
	cl := make(chan string, 8)
	for i := 1; i <= maxUnacknowledgedSubscribes+3; i++ {
		handleToFeederMessage(subscribeMsg(i, "Vehicle.P"+strconv.Itoa(i)), cl, &notif, &count)
		if got := nextLine(lines); got != "" && got[:len(`{"action": "subscribe", "path":[`)] != `{"action": "subscribe", "path":[` {
			t.Errorf("subscription %d: unexpected message to the feeder: %q", i, got)
		}
	}
	if notif != "not-supported" {
		t.Errorf("no feeder acknowledged, state = %q; want not-supported", notif)
	}
}

// D4: subscribe messages that a feeder has acknowledged must not be counted towards the limit
// that makes the server give up on triggers.
func TestSubscribe_AcknowledgingFeederIsNeverCutOff(t *testing.T) {
	lines := pipeFeeder(t)
	toFeeder := make(chan string, 8)
	fromRorC := make(chan string, 64)
	fromCl := make(chan string, 64)
	go feederFrontend(toFeeder, fromRorC, fromCl)
	time.Sleep(50 * time.Millisecond)
	feederRegList = []FeederRegElem{feederRegList[0]} // feederFrontend resets the channel list only

	for i := 1; i <= 3*maxUnacknowledgedSubscribes; i++ {
		toFeeder <- subscribeMsg(i, "Vehicle.P"+strconv.Itoa(i))
		want := `{"action": "subscribe", "path":["Vehicle.P` + strconv.Itoa(i) + `"]}`
		if got := nextLine(lines); got != want {
			t.Fatalf("subscription %d: feeder got %q; want %q", i, got, want)
		}
		// the feeder acknowledges, as the reference feeder does
		feederChannelList[0].Channel <- `{"action": "subscribe", "status": "ok"}`
	}
}

func TestSubscribe_UnacknowledgedSubscribesGiveUpAfterTheLimit(t *testing.T) {
	lines := pipeFeeder(t)
	notif, count := "not-verified", 0
	cl := make(chan string, 8)
	for i := 1; i <= maxUnacknowledgedSubscribes; i++ {
		handleToFeederMessage(subscribeMsg(i, "Vehicle.P"+strconv.Itoa(i)), cl, &notif, &count)
		if nextLine(lines) == "" {
			t.Fatalf("subscription %d was not sent", i)
		}
	}
	handleToFeederMessage(subscribeMsg(99, "Vehicle.Late"), cl, &notif, &count)
	if got := nextLine(lines); got != "" {
		t.Errorf("a subscribe beyond the limit was sent: %q", got)
	}
	if notif != "not-supported" {
		t.Errorf("state = %q; want not-supported", notif)
	}
}