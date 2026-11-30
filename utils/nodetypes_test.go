/**
* (C) 2026 Ford Motor Company
*
* All files and artifacts in this repository are licensed under the
* provisions of the license provided by the LICENSE file in this repository.
*
* Tests for the profile independent node type classification, nodetypes.go,
* and for the shipped server capabilities tree.
**/

package utils

import (
	"strings"
	"testing"
)

func TestNodeTypeClassification(t *testing.T) {
	cases := []struct {
		nodeType NodeTypes_t
		writable bool
		readOnly bool
		upload   bool
		profile  string
	}{
		{ACTUATOR, true, false, false, PROFILE_VEHICLEDATA},
		{SENSOR, false, true, true, PROFILE_VEHICLEDATA},
		{ATTRIBUTE, false, true, false, PROFILE_VEHICLEDATA},
		{RW, true, false, false, PROFILE_DATA},
		{RO, false, true, true, PROFILE_DATA},
		{BRANCH, false, false, false, ""},
		{STRUCT, false, false, false, ""},
		{PROPERTY, false, false, false, ""},
		{PROCEDURE, false, false, false, ""},
		{0, false, false, false, ""},
	}
	for _, c := range cases {
		if got := IsWritableType(c.nodeType); got != c.writable {
			t.Errorf("IsWritableType(%d) = %v; want %v", c.nodeType, got, c.writable)
		}
		if got := IsReadOnlyType(c.nodeType); got != c.readOnly {
			t.Errorf("IsReadOnlyType(%d) = %v; want %v", c.nodeType, got, c.readOnly)
		}
		if got := IsUploadFileType(c.nodeType); got != c.upload {
			t.Errorf("IsUploadFileType(%d) = %v; want %v", c.nodeType, got, c.upload)
		}
		if got := ProfileOfNodeType(c.nodeType); got != c.profile {
			t.Errorf("ProfileOfNodeType(%d) = %q; want %q", c.nodeType, got, c.profile)
		}
	}
}

// The Data profile node types are the string names ro and rw in a binary tree.
func TestDataProfileNodeTypeNames(t *testing.T) {
	if StringToNodetype("ro") != RO || StringToNodetype("rw") != RW {
		t.Error("ro/rw not mapped to RO/RW")
	}
	if NodetypeToString(RO) != "ro" || NodetypeToString(RW) != "rw" {
		t.Error("RO/RW not mapped to ro/rw")
	}
}

// A binary tree with ro/rw nodes survives a write and read, and the node types are kept.
func TestDataProfileTreeRoundTrip(t *testing.T) {
	root := NewBranchNode("Person",
		NewSignalNode("Name", RO, "string", "name", "", "", ""),
		NewSignalNode("Phone", RW, "string", "phone", "", "", ""))
	file := t.TempDir() + "/person.binary"
	VSSWriteTree(file, root)
	got := VSSReadTree(file)
	if got == nil || len(got.Child) != 2 {
		t.Fatalf("tree not read back: %+v", got)
	}
	if got.Child[0].NodeType != RO || got.Child[1].NodeType != RW {
		t.Errorf("node types = %d, %d; want RO, RW", got.Child[0].NodeType, got.Child[1].NodeType)
	}
}

// VISSv3.3 requires Server.Support.Profile in the Server tree, listing the supported profiles.
func TestShippedServerTreeHasSupportProfile(t *testing.T) {
	root := VSSReadTree("../server/vissv2server/forest/server.binary")
	if root == nil {
		t.Fatal("server.binary could not be read")
	}
	var profile *Node_t
	var walk func(n *Node_t, path string)
	walk = func(n *Node_t, path string) {
		path += n.Name
		if path == "Server.Support.Profile" {
			profile = n
		}
		for _, c := range n.Child {
			walk(c, path+".")
		}
	}
	walk(root, "")
	if profile == nil {
		t.Fatal("Server.Support.Profile is missing in server.binary")
	}
	if profile.NodeType != ATTRIBUTE || profile.Datatype != "string[]" {
		t.Errorf("Server.Support.Profile must be an attribute with datatype string[], got %s %s", NodetypeToString(profile.NodeType), profile.Datatype)
	}
	for _, name := range []string{PROFILE_VEHICLEDATA, PROFILE_DATA} {
		if !strings.Contains(profile.DefaultAllowed, "'"+name+"'") {
			t.Errorf("profile %q not in %s", name, profile.DefaultAllowed)
		}
	}
}
