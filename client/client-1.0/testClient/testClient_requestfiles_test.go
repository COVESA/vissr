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
