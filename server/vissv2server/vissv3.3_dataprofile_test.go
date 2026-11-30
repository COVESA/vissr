/**
* (C) 2026 Ford Motor Company
*
* All files and artifacts in the repository at https://github.com/covesa/vissr
* are licensed under the provisions of the license provided by the LICENSE
* file in this repository.
*
* ----------------------------------------------------------------------------
*
* Tests for the VISSv3.3 HIM Data profile, see the Profiles chapter of the
* VISSv3.3 Core specification. The Data profile is identical to the VehicleData
* profile except that the node types attribute and sensor are named ro, and the
* node type actuator is named rw. The tests drive the same server core handlers
* as the VehicleData tests in vissv3.2_test.go, but on a tree that uses ro/rw.
*
* Also covered here: the multiple tree addressability Read must reject wildcards.
**/
package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/covesa/vissr/utils"
)

// buildDataProfileForest writes two binary trees, a Data profile tree and a
// VehicleData profile tree, together with a viss.him file, to a temp directory,
// chdir's into it and loads the forest. The returned function restores the
// working directory.
//
//	Person (Data profile, domain Person.Info.Data)
//	  Name (ro, string)
//	  Contact (branch)
//	    Phone (rw, string)
//	Vehicle (VehicleData profile, domain Vehicle.Car.VehicleData)
//	  Speed (sensor, float)
//	  Mode (actuator, string)
func buildDataProfileForest(t *testing.T) func() {
	t.Helper()
	tmp := t.TempDir()
	origWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd failed: %v", err)
	}
	person := utils.NewBranchNode("Person",
		utils.NewSignalNode("Name", utils.RO, "string", "name", "", "", ""),
		utils.NewBranchNode("Contact", utils.NewSignalNode("Phone", utils.RW, "string", "phone", "", "", "")))
	vehicle := utils.NewBranchNode("Vehicle",
		utils.NewSignalNode("Speed", utils.SENSOR, "float", "speed", "", "", ""),
		utils.NewSignalNode("Mode", utils.ACTUATOR, "string", "mode", "", "", ""))
	utils.VSSWriteTree(filepath.Join(tmp, "person.binary"), person)
	utils.VSSWriteTree(filepath.Join(tmp, "vehicle.binary"), vehicle)

	him := "HIM:\ntype: branch\ndescription: Test forest.\n\n" +
		"HIM.Person:\ntype: direct\ndomain: Person.Info.Data\nversion: 1.0\nlocal: person.binary\ndescription: Data profile tree.\n\n" +
		"HIM.Vehicle:\ntype: direct\ndomain: Vehicle.Car.VehicleData\nversion: 1.0\nlocal: vehicle.binary\ndescription: VehicleData profile tree.\n"
	if err := os.WriteFile(filepath.Join(tmp, "viss.him"), []byte(him), 0644); err != nil {
		t.Fatalf("WriteFile viss.him failed: %v", err)
	}
	if err := os.Chdir(tmp); err != nil {
		t.Fatalf("Chdir failed: %v", err)
	}
	if ok := utils.InitForest("viss.him"); !ok {
		os.Chdir(origWd)
		t.Fatalf("InitForest failed")
	}
	return func() { os.Chdir(origWd) }
}

func errorReason(t *testing.T, got map[string]interface{}) string {
	t.Helper()
	errMap, ok := got["error"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected an error response, got %+v", got)
	}
	reason, _ := errMap["reason"].(string)
	return reason
}

func TestDataProfile_InfoTypeFromDomain(t *testing.T) {
	cleanup := buildDataProfileForest(t)
	defer cleanup()
	if got := utils.GetInfoType(utils.SetRootNodePointer("Person")); got != "Data" {
		t.Errorf("GetInfoType(Person) = %q; want Data", got)
	}
	if got := utils.GetInfoType(utils.SetRootNodePointer("Vehicle")); got != "VehicleData" {
		t.Errorf("GetInfoType(Vehicle) = %q; want VehicleData", got)
	}
}

func TestDataProfile_TreeNodeTypesAreRoRw(t *testing.T) {
	cleanup := buildDataProfileForest(t)
	defer cleanup()
	_, name, ok := func() (int, utils.SearchData_t, bool) { sd, v, ok := resolveSignalPath("Person.Name"); return v, sd, ok }()
	if !ok || utils.VSSgetType(name.NodeHandle) != utils.RO {
		t.Fatalf("Person.Name: ok=%v, want node type ro", ok)
	}
	sd, _, ok := resolveSignalPath("Person.Contact.Phone")
	if !ok || utils.VSSgetType(sd.NodeHandle) != utils.RW {
		t.Fatalf("Person.Contact.Phone: ok=%v, want node type rw", ok)
	}
}

// The metadata of a Data profile tree shall present the node types as ro/rw.
func TestDataProfile_MetadataShowsRoRw(t *testing.T) {
	cleanup := buildDataProfileForest(t)
	defer cleanup()
	root := utils.SetRootNodePointer("Person")
	meta := jsonifyTreeNode(root, "", 0, 10, "")
	for _, want := range []string{`"Name":{"type":"ro"`, `"Phone":{"type":"rw"`} {
		if !strings.Contains(meta, want) {
			t.Errorf("metadata %s\ndoes not contain %s", meta, want)
		}
	}
	if strings.Contains(meta, "sensor") || strings.Contains(meta, "actuator") || strings.Contains(meta, "attribute") {
		t.Errorf("a Data profile tree must not present VehicleData node types: %s", meta)
	}
}

func TestDataProfile_ValidateData_SetRwAllowedRoForbidden(t *testing.T) {
	cleanup := buildDataProfileForest(t)
	defer cleanup()
	cases := []struct {
		path      string
		wantValid bool
	}{
		{"Person.Contact.Phone", true},  // rw, as actuator
		{"Person.Name", false},          // ro, as sensor
		{"Vehicle.Mode", true},          // actuator, unchanged
		{"Vehicle.Speed", false},        // sensor, unchanged
	}
	for _, c := range cases {
		sd, _, ok := resolveSignalPath(c.path)
		if !ok {
			t.Fatalf("%s did not resolve", c.path)
		}
		code, msg := validateData(map[string]interface{}{"action": "set"}, []utils.SearchData_t{sd}, nil)
		if c.wantValid && code != -1 {
			t.Errorf("set on %s rejected: %d %q", c.path, code, msg)
		}
		if !c.wantValid && code != 1 {
			t.Errorf("set on %s must be rejected as invalid_data, got %d %q", c.path, code, msg)
		}
		// A get is always valid.
		if code, msg := validateData(map[string]interface{}{"action": "get"}, []utils.SearchData_t{sd}, nil); code != -1 {
			t.Errorf("get on %s rejected: %d %q", c.path, code, msg)
		}
	}
}

func TestDataProfile_MultiSet_RwForwarded(t *testing.T) {
	cleanup := buildDataProfileForest(t)
	defer cleanup()
	initChannels()
	req := map[string]interface{}{
		"action": "set",
		"data": []interface{}{
			map[string]interface{}{"path": "Person.Contact.Phone", "value": "555"},
			map[string]interface{}{"path": "Vehicle.Mode", "value": "sport"}, // trees of both profiles in one request
		},
		"requestId": "1",
	}
	go handleMultiSetRequest(req, 0, 0)
	select {
	case got := <-serviceDataChan[0]:
		dataArr, ok := got["data"].([]interface{})
		if !ok || len(dataArr) != 2 {
			t.Fatalf("expected 2 resolved elements, got %+v", got)
		}
	case got := <-backendChan[0]:
		t.Fatalf("rw element in a multi set was rejected: %+v", got)
	case <-time.After(2 * time.Second):
		t.Fatalf("no response")
	}
}

func TestDataProfile_MultiSet_RoRejected(t *testing.T) {
	cleanup := buildDataProfileForest(t)
	defer cleanup()
	initChannels()
	req := map[string]interface{}{
		"action": "set",
		"data": []interface{}{
			map[string]interface{}{"path": "Person.Contact.Phone", "value": "555"},
			map[string]interface{}{"path": "Person.Name", "value": "x"}, // ro
		},
		"requestId": "1",
	}
	go handleMultiSetRequest(req, 0, 0)
	select {
	case got := <-backendChan[0]:
		if r := errorReason(t, got); r != "invalid_data" {
			t.Errorf("error.reason = %q; want invalid_data", r)
		}
	case got := <-serviceDataChan[0]:
		t.Fatalf("ro element in a multi set was forwarded: %+v", got)
	case <-time.After(2 * time.Second):
		t.Fatalf("no response")
	}
}

func TestDataProfile_MultiGet_ResolvesBothProfiles(t *testing.T) {
	cleanup := buildDataProfileForest(t)
	defer cleanup()
	initChannels()
	req := map[string]interface{}{"action": "get", "data": []interface{}{"Person.Name", "Vehicle.Speed"}, "requestId": "1"}
	go handleMultiGetRequest(req, 0, 0)
	select {
	case got := <-serviceDataChan[0]:
		var paths []string
		if err := json.Unmarshal([]byte(got["path"].(string)), &paths); err != nil || len(paths) != 2 {
			t.Fatalf("resolved path = %v, err=%v", got["path"], err)
		}
	case got := <-backendChan[0]:
		t.Fatalf("unexpected error: %+v", got)
	case <-time.After(2 * time.Second):
		t.Fatalf("no response")
	}
}

// CORE/TRANSPORT: the paths of a multiple tree addressability Read SHALL NOT contain wildcards.
func TestHandleMultiGetRequest_WildcardRejected(t *testing.T) {
	cleanup := buildDataProfileForest(t)
	defer cleanup()
	for _, p := range []string{"Person.*", "Person.Contact.*", "Vehicle.*", "*"} {
		initChannels()
		req := map[string]interface{}{"action": "get", "data": []interface{}{"Person.Name", p}, "requestId": "1"}
		go handleMultiGetRequest(req, 0, 0)
		select {
		case got := <-backendChan[0]:
			if r := errorReason(t, got); r != "unavailable_data" {
				t.Errorf("wildcard %q: error.reason = %q; want unavailable_data", p, r)
			}
		case got := <-serviceDataChan[0]:
			t.Errorf("wildcard %q was expanded and forwarded: %+v", p, got)
		case <-time.After(2 * time.Second):
			t.Fatalf("wildcard %q: no response", p)
		}
	}
}

func TestHandleMultiSetRequest_WildcardRejected(t *testing.T) {
	cleanup := buildDataProfileForest(t)
	defer cleanup()
	initChannels()
	req := map[string]interface{}{
		"action":    "set",
		"data":      []interface{}{map[string]interface{}{"path": "Person.Contact.*", "value": "1"}},
		"requestId": "1",
	}
	go handleMultiSetRequest(req, 0, 0)
	select {
	case got := <-backendChan[0]:
		if r := errorReason(t, got); r != "unavailable_data" {
			t.Errorf("error.reason = %q; want unavailable_data", r)
		}
	case got := <-serviceDataChan[0]:
		t.Fatalf("wildcard in multi set was forwarded: %+v", got)
	case <-time.After(2 * time.Second):
		t.Fatalf("no response")
	}
}

// The first element that fails validation determines the error, also across profiles.
func TestHandleMultiGetRequest_FirstFailingElementDeterminesError(t *testing.T) {
	cleanup := buildDataProfileForest(t)
	defer cleanup()
	initChannels()
	req := map[string]interface{}{"action": "get", "data": []interface{}{"Person.Name", "Person.Nope", 7}, "requestId": "1"}
	go handleMultiGetRequest(req, 0, 0)
	select {
	case got := <-backendChan[0]:
		if r := errorReason(t, got); r != "unavailable_data" { // not invalid_data from the later element
			t.Errorf("error.reason = %q; want unavailable_data from the first failing element", r)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("no response")
	}
}

// The shipped viss.him must load, including the Data profile example tree, whose node
// types are ro/rw, and the server tree that declares the supported profiles.
func TestShippedForest_DataProfileExampleTree(t *testing.T) {
	origWd, _ := os.Getwd()
	defer os.Chdir(origWd)
	if err := os.Chdir("."); err != nil { // viss.him and forest/ are in this package directory
		t.Fatal(err)
	}
	if ok := utils.InitForest("viss.him"); !ok {
		t.Fatal("InitForest(viss.him) failed")
	}
	root := utils.SetRootNodePointer("Driver")
	if root == nil {
		t.Fatal("the Driver tree is not in the forest")
	}
	if got := utils.GetInfoType(root); got != "Data" {
		t.Errorf("GetInfoType(Driver) = %q; want Data", got)
	}
	cases := []struct {
		path     string
		nodeType utils.NodeTypes_t
	}{
		{"Driver.Name", utils.RO},
		{"Driver.Emergency.BloodType", utils.RO},
		{"Driver.Preferences.Language", utils.RW},
		{"Driver.Preferences.SeatMemorySlot", utils.RW},
		{"Driver.Emergency.ContactPhone", utils.RW},
	}
	for _, c := range cases {
		sd, _, ok := resolveSignalPath(c.path)
		if !ok {
			t.Errorf("%s did not resolve", c.path)
			continue
		}
		if got := utils.VSSgetType(sd.NodeHandle); got != c.nodeType {
			t.Errorf("%s: node type %s; want %s", c.path, utils.NodetypeToString(got), utils.NodetypeToString(c.nodeType))
		}
	}
	if sd, _, ok := resolveSignalPath("Server.Support.Profile"); !ok || utils.VSSgetDefault(sd.NodeHandle) == "" {
		t.Errorf("Server.Support.Profile missing or without value in the shipped server tree")
	}
}
