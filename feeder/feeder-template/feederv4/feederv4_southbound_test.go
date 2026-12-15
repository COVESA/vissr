/**
* (C) 2026 Ford Motor Company
*
* All files and artifacts in the repository at https://github.com/covesa/vissr
* are licensed under the provisions of the license provided by the LICENSE
* file in this repository.
*
* ----------------------------------------------------------------------------
*
* Tests of the feeder side of the southbound API (viss-southbound-api).
**/
package main

import (
	"strings"
	"testing"
)

// D14: the scope is compared on whole path segments.
func TestInFeederScope_ComparesWholePathSegments(t *testing.T) {
	cases := []struct {
		path  string
		scope []string
		want  bool
	}{
		{"Vehicle.Speed", []string{"Vehicle"}, true},
		{"Vehicle", []string{"Vehicle"}, true},
		{"VehicleX.Speed", []string{"Vehicle"}, false},
		{"Vehicle", []string{"Vehicle.Speed"}, false},
		{"Vehicle.SpeedLimit", []string{"Vehicle.Speed"}, false},
		{"Vehicle.Speed", []string{"Trailer1", "Vehicle.Speed"}, true},
		{"Trailer1.Chassis.Axle", []string{"Vehicle", "Trailer1"}, true},
		{"Vehicle.Speed", []string{""}, false},
		{"Vehicle.Speed", nil, false},
	}
	for _, c := range cases {
		if got := inFeederScope(c.path, c.scope); got != c.want {
			t.Errorf("inFeederScope(%q, %v) = %v; want %v", c.path, c.scope, got, c.want)
		}
	}
}

// D17: the server gives every feeder the defaults of all trees, the feeder writes only its own.
func TestUpdate_OnlyDefaultsInTheFeederScopeAreWritten(t *testing.T) {
	rec := &recorder{}
	srv := fakeRedis(t, rec, "+OK\r\n")
	client := newTestRedisClient(srv.addr())
	defer client.Close()
	withStorage(t, "redis", nil, client, nil)

	msg := `{"action":"update","defaultList":[` +
		`{"path":"Vehicle.Powertrain.Type","default":"COMBUSTION"},` +
		`{"path":"Trailer1.Chassis.Type","default":"FLATBED"},` +
		`{"path":"VehicleX.Speed","default":"1"},` +
		`{"path":"","default":"x"}]}`
	cfg := ConfigData{Name: "VehicleFeeder", InfoType: "Data", Scope: []string{"Vehicle"}}
	handleServerMessage([]byte(msg), make(chan DomainData, 4), make(chan string, 4), cfg)

	var keys []string
	for _, cmd := range rec.all() {
		keys = append(keys, strings.Join(cmd[:2], " "))
	}
	if len(keys) != 1 || !strings.Contains(strings.ToLower(keys[0]), "vehicle.powertrain.type") {
		t.Errorf("state storage writes = %v; want only Vehicle.Powertrain.Type", keys)
	}
}