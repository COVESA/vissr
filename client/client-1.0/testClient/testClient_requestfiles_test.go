/**
* (C) 2026 Ford Motor Company
*
* All files and artifacts in the repository at https://github.com/covesa/vissr
* are licensed under the provisions of the license provided by the LICENSE
* file in this repository.
*
* ----------------------------------------------------------------------------
*
* Tests for the request files of the test client, one per HIM information type,
* and for the selection of the file.
**/
package main

import (
	"os"
	"strings"
	"testing"
)

func TestTestDataFileName(t *testing.T) {
	cases := map[string]string{
		"vehicleData": "testRequests-vehicleData.json",
		"data":        "testRequests-data.json",
		"":            "testRequests-vehicleData.json", // the default
	}
	for infoType, want := range cases {
		if got := testDataFileName(infoType); got != want {
			t.Errorf("testDataFileName(%q) = %q; want %q", infoType, got, want)
		}
	}
}

// Both request files must parse, and the commands that they list must be well formed.
func TestRequestFilesParse(t *testing.T) {
	for _, infoType := range []string{"vehicleData", "data"} {
		fname := testDataFileName(infoType)
		data, err := os.ReadFile(fname)
		if err != nil {
			t.Fatalf("%s: %v", fname, err)
		}
		httpCommandList, wsCommandList, mqttCommandList, grpcCommandList, udsCommandList = nil, nil, nil, nil, nil
		if protocols := jsonToStructList(string(data)); protocols == 0 {
			t.Errorf("%s: no protocol lists found", fname)
		}
		if len(httpCommandList) == 0 || len(wsCommandList) == 0 {
			t.Errorf("%s: http (%d) and ws (%d) must both have requests", fname, len(httpCommandList), len(wsCommandList))
		}
	}
}

// The Data profile file shall exercise ro/rw behaviour on the Data profile example tree
// (Driver), and not refer to the VehicleData example tree.
func TestDataRequestFileUsesDataProfileTree(t *testing.T) {
	data, err := os.ReadFile(testDataFileName("data"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if strings.Contains(text, "Vehicle.") {
		t.Errorf("the Data profile request file refers to the VehicleData tree")
	}
	for _, want := range []string{
		`"path": "Driver.Name"`,                  // ro read
		`"path": "Driver.Preferences.Language"`,  // rw
		`"Driver.Name",`,                         // ro in a multiple tree addressability Read
		`"action": "discover"`,                   // discovery of a Data profile tree and of the forest
		`Server.Support.Profile`,                 // the profile support declaration
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the Data profile request file does not contain %s", want)
		}
	}
}

func TestProtocolIndex(t *testing.T) {
	for i, p := range testedProtocols {
		if protocolIndex(p) < 0 || protocolIndex(p) >= len(testedProtocols) {
			t.Errorf("protocol %q (position %d) has index %d, outside doneChannel of size %d", p, i, protocolIndex(p), len(testedProtocols))
		}
	}
	seen := map[int]string{}
	for _, p := range testedProtocols {
		if other, dup := seen[protocolIndex(p)]; dup {
			t.Errorf("protocols %q and %q share done channel index %d", p, other, protocolIndex(p))
		}
		seen[protocolIndex(p)] = p
	}
	if protocolIndex("nosuch") != -1 {
		t.Errorf("unknown protocol must have index -1")
	}
}

// A protocol without requests in the request file must not be started. main waits on the done
// channel only of started testers, and the Data profile file has no uds, grpc and mqtt requests,
// which earlier made the testClient wait forever after the ws tests.
func TestStartProtocolTester_SkipsProtocolsWithoutRequests(t *testing.T) {
	httpCommandList, wsCommandList, mqttCommandList, grpcCommandList, udsCommandList = nil, nil, nil, nil, nil
	for _, p := range testedProtocols {
		if startProtocolTester(p) {
			t.Errorf("a tester was started for %q, which has no requests", p)
		}
	}
	if startProtocolTester("nosuch") {
		t.Errorf("a tester was started for an unknown protocol")
	}
}

// Protocols that the Data profile request file lists are exactly the ones that can be started,
// the rest are skipped, so the loop in main terminates after the last of them.
func TestDataRequestFileProtocolsToRun(t *testing.T) {
	data, err := os.ReadFile(testDataFileName("data"))
	if err != nil {
		t.Fatal(err)
	}
	httpCommandList, wsCommandList, mqttCommandList, grpcCommandList, udsCommandList = nil, nil, nil, nil, nil
	jsonToStructList(string(data))
	have := map[string]bool{
		"http": len(httpCommandList) > 0, "ws": len(wsCommandList) > 0, "mqtt": len(mqttCommandList) > 0,
		"grpc": len(grpcCommandList) > 0, "uds": len(udsCommandList) > 0,
	}
	if !have["http"] || !have["ws"] {
		t.Errorf("the Data profile request file must have http and ws requests, have=%v", have)
	}
	skipped := 0
	for _, p := range testedProtocols {
		if !have[p] {
			skipped++
		}
	}
	t.Logf("protocols without requests, skipped by the testClient: %d of %d", skipped, len(testedProtocols))
}
