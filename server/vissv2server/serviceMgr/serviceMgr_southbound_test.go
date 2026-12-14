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
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/bradfitz/gomemcache/memcache"
	"github.com/covesa/vissr/utils"
	"github.com/go-redis/redis"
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

// --- Registration (southbound API section 5.3) ---

func regRequest(action, name string) []byte {
	return []byte(`{"action": "` + action + `", "name": "` + name + `"}`)
}

// D10: every response is valid JSON, also the one to a deregistration.
func TestRegistration_ResponsesAreValidJson(t *testing.T) {
	cases := map[string][]byte{
		"reg":          regRequest("reg", "VehicleFeeder"),
		"dereg":        regRequest("dereg", "VehicleFeeder"),
		"dereg other":  regRequest("dereg", "Nobody"),
		"quote name":   regRequest("reg", `a\"b`),
		"bad json":     []byte(`not json`),
		"bad action":   regRequest("foo", "x"),
		"missing name": []byte(`{"action": "reg"}`),
	}
	for name, req := range cases {
		resp, _ := processFeederRegRequest(req, "1", []string{"VehicleFeeder"})
		if !json.Valid([]byte(resp)) {
			t.Errorf("%s: response is not valid JSON: %s", name, resp)
		}
	}
	resp, _ := processFeederRegRequest(regRequest("dereg", "VehicleFeeder"), "1", nil)
	if resp != `{"action": "dereg", "name": "VehicleFeeder"}` {
		t.Errorf("dereg response = %s", resp)
	}
	resp, elem := processFeederRegRequest(regRequest("reg", "VehicleFeeder"), "7", nil)
	if resp != `{"action": "reg", "name": "VehicleFeeder", "sockfile": "`+FEEDER_REG_DIR+`feederReg7.sock"}` || elem.InfoType != "Data" {
		t.Errorf("reg response = %s, element = %+v", resp, elem)
	}
}

// D9: a name that is registered is rejected, and the server then does nothing with the request.
func TestRegistration_NameClashIsRejected(t *testing.T) {
	resp, elem := processFeederRegRequest(regRequest("reg", "A"), "2", []string{"A"})
	if resp != `{"action": "error"}` {
		t.Errorf("response = %s; want the error response", resp)
	}
	if elem.InfoType != "error" {
		t.Errorf("InfoType = %q; a rejected request must not be forwarded to the service manager", elem.InfoType)
	}
}

// D7: the number of feeders is limited to what the server has channels for.
func TestRegistration_MaxFeedersIsEnforced(t *testing.T) {
	var names []string
	for i := 0; i < MAXFEEDERS; i++ {
		names = append(names, "F"+strconv.Itoa(i))
	}
	resp, elem := processFeederRegRequest(regRequest("reg", "OneTooMany"), "9", names)
	if resp != `{"action": "error"}` || elem.InfoType != "error" {
		t.Errorf("registration beyond the limit: response = %s, InfoType = %q", resp, elem.InfoType)
	}
	if resp, _ = processFeederRegRequest(regRequest("dereg", "F0"), "9", names); resp == `{"action": "error"}` {
		t.Errorf("deregistration must be possible when the limit is reached")
	}
}

// D7: each connected feeder gets its own channel slot, so the limit and the retry logic work.
func TestRegistration_EachFeederGetsItsOwnChannelSlot(t *testing.T) {
	resetFeederGlobals()
	dir, err := os.MkdirTemp("", "vf")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	seen := map[int]bool{}
	for i := 0; i < MAXFEEDERS; i++ {
		sock := filepath.Join(dir, "f"+strconv.Itoa(i)+".sock")
		l, err := net.Listen("unix", sock)
		if err != nil {
			t.Skip("unix sockets are not available: ", err)
		}
		defer l.Close()
		go func() {
			if c, err := l.Accept(); err == nil {
				defer c.Close()
				time.Sleep(time.Second)
			}
		}()
		elem := decodeFeederRegRequest(regRequest("reg", "F"+strconv.Itoa(i)), strconv.Itoa(i))
		elem.SockFile = sock
		connectToFeeder(&elem)
		updateFeederRegList(elem)
		if elem.Conn == nil || elem.ChannelIndex < 0 {
			t.Fatalf("feeder %d: conn=%v channel index=%d", i, elem.Conn != nil, elem.ChannelIndex)
		}
		if seen[elem.ChannelIndex] {
			t.Fatalf("feeder %d got channel slot %d, which another feeder has", i, elem.ChannelIndex)
		}
		seen[elem.ChannelIndex] = true
	}
	for i := range feederRegList {
		if feederRegList[i].Conn != nil {
			feederRegList[i].Conn.Close()
		}
	}
}

// --- Subscriptions that end without a client unsubscribe (southbound API 6.4, D11) ---

func TestEndedSubscriptions_FeedersAreToldToUnsubscribe(t *testing.T) {
	saved := toFeeder
	defer func() { toFeeder = saved }()
	toFeeder = make(chan string, 8)
	list := []SubscriptionState{
		{SubscriptionId: 5, RouterId: "1?1", Path: []string{"Vehicle.Speed"}, FilterList: []utils.FilterObject{{Type: "change"}}},
		{SubscriptionId: 6, RouterId: "1?2", Path: []string{"Vehicle.Rpm"}, FilterList: []utils.FilterObject{{Type: "change"}}},
	}
	// the client behind RouterId 1?1 disconnects
	list = handleInternalKillSubscriptions(map[string]interface{}{"action": "internal-killsubscriptions", "RouterId": "1?1"}, list)
	if len(list) != 1 || list[0].SubscriptionId != 6 {
		t.Fatalf("subscription list = %+v", list)
	}
	select {
	case m := <-toFeeder:
		if m != `{"action": "unsubscribe", "subscriptionId": "5"}` {
			t.Errorf("message to the feeder side = %s", m)
		}
	default:
		t.Fatal("the feeders were not told that subscription 5 ended")
	}
	select {
	case m := <-toFeeder:
		t.Errorf("unexpected message for the subscription that is still active: %s", m)
	default:
	}
}

// The notification list of the feeder is purged: through the real feeder frontend the feeder
// gets an unsubscribe for the paths that no remaining subscription uses.
func TestEndedSubscriptions_FeederNotificationListIsPurged(t *testing.T) {
	lines := pipeFeeder(t)
	notif, count := "supported", 0
	cl := make(chan string, 8)
	handleToFeederMessage(subscribeMsg(5, "Vehicle.Speed"), cl, &notif, &count)
	if got := nextLine(lines); got == "" {
		t.Fatal("subscribe was not sent")
	}
	handleToFeederMessage(`{"action": "unsubscribe", "subscriptionId": "5"}`, cl, &notif, &count)
	if got := nextLine(lines); got != `{"action": "unsubscribe", "path":["Vehicle.Speed"]}` {
		t.Errorf("feeder got %q", got)
	}
}

func TestEndedSubscriptions_NoFeederInterfaceDoesNotBlock(t *testing.T) {
	saved := toFeeder
	defer func() { toFeeder = saved }()
	toFeeder = nil
	done := make(chan struct{})
	go func() {
		notifyFeedersOfEndedSubscription("1")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("blocked")
	}
}

// --- Range and change filters with several paths (southbound API 7.3, D18) ---

// pathBackend is a state storage where each path has its own datapoint.
type pathBackend struct{ dp map[string]string }

func (p *pathBackend) Get(path string) string {
	if v, ok := p.dp[path]; ok {
		return `{"value":"` + v + `", "ts":"2026-12-14T10:00:00.000Z"}`
	}
	return `{"value":"viss-inline:Data-not-available", "ts":"2026-12-14T10:00:00.000Z"}`
}
func (p *pathBackend) Set(path, value string) string { return "" }

func twoPathSubscription(filterType, parameter string) SubscriptionState {
	return SubscriptionState{
		SubscriptionId: 1,
		RouterId:       "1?1",
		Path:           []string{"Vehicle.A", "Vehicle.B"},
		FilterList:     []utils.FilterObject{{Type: filterType, Parameter: parameter}},
	}
}

func withPathBackend(t *testing.T, dp map[string]string) *pathBackend {
	t.Helper()
	saved := stateBackend
	t.Cleanup(func() { stateBackend = saved })
	b := &pathBackend{dp: dp}
	stateBackend = b
	return b
}

func notifications(ch chan map[string]interface{}) int {
	n := 0
	for {
		select {
		case <-ch:
			n++
		default:
			return n
		}
	}
}

// A trigger for the second path of a change subscription gives a notification.
func TestChangeFilter_TriggerForNonFirstPathIsEvaluated(t *testing.T) {
	b := withPathBackend(t, map[string]string{"Vehicle.A": "1", "Vehicle.B": "1"})
	backendChan := make(chan map[string]interface{}, 8)
	sub := twoPathSubscription("change", `{"logic-op":"ne", "diff":"0"}`)
	// as handleServiceSubscribe does
	sub.LatestDataPoint = getVehicleData("Vehicle.A")
	sub.LatestDataPoints = map[string]string{"Vehicle.A": sub.LatestDataPoint, "Vehicle.B": getVehicleData("Vehicle.B")}
	list := []SubscriptionState{sub}

	b.dp["Vehicle.B"] = "2"
	list = checkRCFilterAndIssueMessages("Vehicle.B", list, backendChan)
	if got := notifications(backendChan); got != 1 {
		t.Fatalf("notifications after a change of the second path = %d; want 1", got)
	}
	// no change since last time: no notification
	list = checkRCFilterAndIssueMessages("Vehicle.B", list, backendChan)
	if got := notifications(backendChan); got != 0 {
		t.Errorf("notifications without a change = %d; want 0", got)
	}
	// the first path still works, and is not confused by the other path's baseline
	b.dp["Vehicle.A"] = "5"
	checkRCFilterAndIssueMessages("Vehicle.A", list, backendChan)
	if got := notifications(backendChan); got != 1 {
		t.Errorf("notifications after a change of the first path = %d; want 1", got)
	}
}

// Polling (no triggered path) looks at all paths of the subscription.
func TestChangeFilter_PollingEvaluatesAllPaths(t *testing.T) {
	b := withPathBackend(t, map[string]string{"Vehicle.A": "1", "Vehicle.B": "1"})
	backendChan := make(chan map[string]interface{}, 8)
	sub := twoPathSubscription("change", `{"logic-op":"ne", "diff":"0"}`)
	sub.LatestDataPoint = getVehicleData("Vehicle.A")
	sub.LatestDataPoints = map[string]string{"Vehicle.A": sub.LatestDataPoint, "Vehicle.B": getVehicleData("Vehicle.B")}
	list := []SubscriptionState{sub}
	b.dp["Vehicle.B"] = "9"
	checkRCFilterAndIssueMessages("", list, backendChan)
	if got := notifications(backendChan); got != 1 {
		t.Errorf("notifications = %d; want 1", got)
	}
}

// A trigger for a path that is not in the subscription is ignored.
func TestChangeFilter_TriggerForOtherPathIsIgnored(t *testing.T) {
	b := withPathBackend(t, map[string]string{"Vehicle.A": "1", "Vehicle.B": "1"})
	backendChan := make(chan map[string]interface{}, 8)
	sub := twoPathSubscription("change", `{"logic-op":"ne", "diff":"0"}`)
	sub.LatestDataPoint = getVehicleData("Vehicle.A")
	sub.LatestDataPoints = map[string]string{"Vehicle.A": sub.LatestDataPoint, "Vehicle.B": getVehicleData("Vehicle.B")}
	b.dp["Vehicle.B"] = "2"
	checkRCFilterAndIssueMessages("Vehicle.Other", []SubscriptionState{sub}, backendChan)
	if got := notifications(backendChan); got != 0 {
		t.Errorf("notifications = %d; want 0", got)
	}
}

func TestRangeFilter_TriggerForNonFirstPathIsEvaluated(t *testing.T) {
	withPathBackend(t, map[string]string{"Vehicle.A": "1", "Vehicle.B": "50"})
	backendChan := make(chan map[string]interface{}, 8)
	sub := twoPathSubscription("range", `{"logic-op":"gt", "boundary":"10"}`)
	sub.LatestDataPoint = getVehicleData("Vehicle.A")
	checkRCFilterAndIssueMessages("Vehicle.B", []SubscriptionState{sub}, backendChan)
	if got := notifications(backendChan); got != 1 {
		t.Errorf("notifications = %d; want 1 for Vehicle.B above the boundary", got)
	}
}

// Subscriptions created without the per-path baseline (e.g. a test or an older path) still work.
func TestChangeFilter_SingleFirstPathWithoutBaselineMapStillWorks(t *testing.T) {
	b := withPathBackend(t, map[string]string{"Vehicle.A": "1"})
	backendChan := make(chan map[string]interface{}, 8)
	sub := SubscriptionState{SubscriptionId: 1, RouterId: "1?1", Path: []string{"Vehicle.A"},
		FilterList: []utils.FilterObject{{Type: "change", Parameter: `{"logic-op":"ne", "diff":"0"}`}}}
	sub.LatestDataPoint = getVehicleData("Vehicle.A")
	list := []SubscriptionState{sub}
	b.dp["Vehicle.A"] = "2"
	list = checkRCFilterAndIssueMessages("Vehicle.A", list, backendChan)
	if got := notifications(backendChan); got != 1 {
		t.Errorf("notifications = %d; want 1", got)
	}
	checkRCFilterAndIssueMessages("Vehicle.A", list, backendChan)
	if got := notifications(backendChan); got != 0 {
		t.Errorf("second evaluation without a change gave %d notifications", got)
	}
}

// --- State storage that cannot be read (southbound API 4.2, D13) ---

// A refused connection: the port was free a moment ago and nothing listens on it.
func unusedTCPAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("tcp is not available: ", err)
	}
	a := l.Addr().String()
	l.Close()
	return a
}

func valueOf(t *testing.T, dp string) string {
	t.Helper()
	var m struct {
		Value string `json:"value"`
		Ts    string `json:"ts"`
	}
	if err := json.Unmarshal([]byte(dp), &m); err != nil {
		t.Fatalf("not a datapoint: %q: %v", dp, err)
	}
	if m.Ts == "" {
		t.Errorf("datapoint %q has no ts", dp)
	}
	return m.Value
}

func TestGet_UnreadableStateStorageGivesTheDatabaseErrorValue(t *testing.T) {
	if utils.InlineErrorDatabaseError != "viss-inline:Database-error" {
		t.Fatalf("InlineErrorDatabaseError = %q", utils.InlineErrorDatabaseError)
	}
	addr := unusedTCPAddr(t)
	backends := map[string]StorageBackend{
		"redis":    newRedisBackend(redis.NewClient(&redis.Options{Network: "tcp", Addr: addr, DialTimeout: time.Second}), nil),
		"memcache": newMemcacheBackend(memcache.New(addr), nil),
		"sqlite": func() StorageBackend {
			db := openTestSqlite()
			db.Close() // a closed database cannot be queried
			return newSqliteBackend(db)
		}(),
	}
	for name, b := range backends {
		if got := valueOf(t, b.Get("Vehicle.Speed")); got != utils.InlineErrorDatabaseError {
			t.Errorf("%s: value = %q; want %q", name, got, utils.InlineErrorDatabaseError)
		}
	}
}

// A state storage that can be read but has no datapoint is not a database error.
func TestGet_MissingDatapointIsNotADatabaseError(t *testing.T) {
	db := openTestSqlite()
	defer db.Close()
	if got := valueOf(t, newSqliteBackend(db).Get("Vehicle.NotInTheTable")); got != utils.InlineErrorDataNotAvailable {
		t.Errorf("sqlite: value = %q; want %q", got, utils.InlineErrorDataNotAvailable)
	}
}