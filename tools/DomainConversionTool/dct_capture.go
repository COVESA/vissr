/**
* (C) 2026 Ford Motor Company
*
* All files and artifacts in the repository at https://github.com/covesa/vissr
* are licensed under the provisions of the license provided by the LICENSE file in this repository.
*
**/

package main

import (
	"fmt"
	"strconv"
	"strings"
)

// The capturePeriod field of the conversion file is a uint16:
//
//	0                    the feeder shall not issue read requests on the signal
//	1 .. 14999           the period in milliseconds
//	15000                reserved, never written by DCT
//	15001 .. 65535       the period in seconds, after subtraction of 15000 (1 .. 50535 s)
const (
	captureMsLimit    = 15000
	captureMaxSeconds = 65535 - captureMsLimit

	defaultNormalCaptureMs = 50
	defaultFastCaptureMs   = 10
)

// CaptureDefaults are the periods, in milliseconds, assigned to the signals that do not define their own.
type CaptureDefaults struct {
	NormalMs int
	FastMs   int
}

var builtInCaptureDefaults = CaptureDefaults{NormalMs: defaultNormalCaptureMs, FastMs: defaultFastCaptureMs}

// parseCaptureValue parses a capture period given as a whole number of milliseconds,
// optionally followed by the unit ms or s, e.g. 50, 50ms, 2s. The result is in milliseconds.
func parseCaptureValue(s string) (int, error) {
	text := strings.ToLower(strings.TrimSpace(s))
	mult := 1
	switch {
	case strings.HasSuffix(text, "ms"):
		text = strings.TrimSpace(strings.TrimSuffix(text, "ms"))
	case strings.HasSuffix(text, "s"):
		text = strings.TrimSpace(strings.TrimSuffix(text, "s"))
		mult = 1000
	}
	n, err := strconv.ParseUint(text, 10, 32)
	if err != nil || n > 100000000 {
		return 0, fmt.Errorf("%q is not a valid capture period, use a whole number of milliseconds, optionally followed by ms or s", s)
	}
	return int(n) * mult, nil
}

// encodeCapturePeriod converts milliseconds to the uint16 representation of the conversion file.
// Periods of 15 s and above are stored in whole seconds.
func encodeCapturePeriod(ms int) (uint16, error) {
	switch {
	case ms < 0:
		return 0, fmt.Errorf("capture period %d ms is negative", ms)
	case ms < captureMsLimit:
		return uint16(ms), nil
	case ms%1000 != 0:
		return 0, fmt.Errorf("capture period %d ms is not representable, periods of %d s or more must be a whole number of seconds", ms, captureMsLimit/1000)
	case ms/1000 > captureMaxSeconds:
		return 0, fmt.Errorf("capture period %d s is too long, the maximum is %d s", ms/1000, captureMaxSeconds)
	}
	return uint16(captureMsLimit + ms/1000), nil
}

// decodeCapturePeriod converts the uint16 representation to milliseconds.
func decodeCapturePeriod(v uint16) (int, error) {
	switch {
	case v < captureMsLimit:
		return int(v), nil
	case v == captureMsLimit:
		return 0, fmt.Errorf("capture period value %d is reserved", v)
	}
	return int(v-captureMsLimit) * 1000, nil
}

// formatCapture describes a period in milliseconds for messages.
func formatCapture(ms int) string {
	switch {
	case ms == 0:
		return "0 (no read requests)"
	case ms >= captureMsLimit && ms%1000 == 0:
		return fmt.Sprintf("%d s", ms/1000)
	}
	return fmt.Sprintf("%d ms", ms)
}

// captureDefaultsFromOptions applies the command line values, if given, to the built in defaults.
func captureDefaultsFromOptions(normal string, fast string) (CaptureDefaults, error) {
	def := builtInCaptureDefaults
	for _, o := range []struct {
		name  string
		value string
		dest  *int
	}{{"normalcapture", normal, &def.NormalMs}, {"fastcapture", fast, &def.FastMs}} {
		if o.value == "" {
			continue
		}
		ms, err := parseCaptureValue(o.value)
		if err == nil {
			_, err = encodeCapturePeriod(ms)
		}
		if err != nil {
			return def, fmt.Errorf("option %s: %w", o.name, err)
		}
		*o.dest = ms
	}
	return def, nil
}
