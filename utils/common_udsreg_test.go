/**
* (C) 2026 Ford Motor Company
*
* All files and artifacts in the repository at https://github.com/covesa/vissr
* are licensed under the provisions of the license provided by the LICENSE
* file in this repository.
**/
package utils

import "testing"

// The server, redisInit, redisVinFeeder and histctrlSim all look up socket paths with the root
// name "*", so both UDS registration files that are shipped must have a "*" entry that has all
// the socket paths (southbound API 8.1, D16).
func TestShippedUdsRegistrationFiles_AllLookupsResolve(t *testing.T) {
	saved := func() []UdsReg { udsRegListMu.RLock(); defer udsRegListMu.RUnlock(); return udsRegList }()
	defer func() { udsRegListMu.Lock(); udsRegList = saved; udsRegListMu.Unlock() }()

	for _, file := range []string{"../server/vissv2server/uds-registration.json", "../server/vissv2server/uds-registration.docker.json"} {
		if ReadUdsRegistrations(file) == nil {
			t.Fatalf("%s: could not be read", file)
		}
		for _, name := range []string{"redis", "memcache", "history", "serverFeeder"} {
			if got := GetUdsPath("*", name); got == "" {
				t.Errorf("%s: no socket path for %q with the root name *", file, name)
			}
		}
	}
}