/**
* (C) 2026 Ford Motor Company
*
* All files and artifacts in the repository at https://github.com/covesa/vissr
* are licensed under the provisions of the license provided by the LICENSE file in this repository.
*
**/

package main

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// CvtRecord is a decoded record of a conversion file.
type CvtRecord struct {
	MapIndex      uint16 `json:"mapIndex"`
	Name          string `json:"name"`
	Type          string `json:"type"`
	Datatype      string `json:"datatype"`
	ConvertIndex  uint16 `json:"convertIndex"`
	CapturePeriod *int   `json:"capturePeriodMs"` // nil in format 1, which has no such field
	CaptureRaw    *int   `json:"captureRaw"`
	Partner       string `json:"partner"` // the name of the other signal of the pair
}

// CvtFile is a decoded conversion file.
type CvtFile struct {
	Format  int         `json:"format"`
	Records []CvtRecord `json:"records"`
}

var typeNames = map[uint8]string{0: "sensor", 1: "actuator", 2: "attribute"}

var datatypeNames = func() map[uint8]string {
	names := make(map[uint8]string)
	for name, i := range datatypeIndex {
		// the first name in the sorted order that is not an alias
		if old, ok := names[uint8(i)]; !ok || len(name) < len(old) || (len(name) == len(old) && name < old) {
			names[uint8(i)] = name
		}
	}
	// prefer the names of the VSS specification for the types that have aliases
	names[8], names[9], names[20], names[21] = "float", "double", "float[]", "double[]"
	return names
}()

// decodeCvt decodes a conversion file of any format that DCT can write. It is written independently of the
// encoder, and rejects files that are not consistent, e.g. unknown versions and truncated records.
func decodeCvt(b []byte) (*CvtFile, error) {
	if len(b) == 0 {
		return nil, errors.New("the file is empty")
	}
	f := &CvtFile{Format: cvtFormatLegacy}
	p := 0
	count := -1
	if len(b) >= 3 && b[0] == 0xFF && b[1] == 0xFF && b[2] == 0x00 {
		if len(b) < cvtHeaderSize || string(b[3:6]) != "CVT" {
			return nil, errors.New("the file has an incorrect header")
		}
		f.Format = int(b[6])
		if f.Format != cvtFormatCurrent {
			return nil, fmt.Errorf("unknown conversion file format version %d", f.Format)
		}
		count = int(binary.LittleEndian.Uint16(b[7:]))
		p = cvtHeaderSize
	}
	fixed := 4
	if f.Format >= cvtFormatCurrent {
		fixed = 6
	}
	for p < len(b) {
		if p+3 > len(b) {
			return nil, fmt.Errorf("record %d is truncated", len(f.Records))
		}
		var r CvtRecord
		r.MapIndex = binary.LittleEndian.Uint16(b[p:])
		n := int(b[p+2])
		p += 3
		if p+n+fixed > len(b) {
			return nil, fmt.Errorf("record %d is truncated", len(f.Records))
		}
		r.Name = string(b[p : p+n])
		p += n
		if t, ok := typeNames[b[p]]; ok {
			r.Type = t
		} else {
			r.Type = fmt.Sprintf("unknown (%d)", b[p])
		}
		if dt, ok := datatypeNames[b[p+1]]; ok {
			r.Datatype = dt
		} else {
			r.Datatype = fmt.Sprintf("unknown (%d)", b[p+1])
		}
		r.ConvertIndex = binary.LittleEndian.Uint16(b[p+2:])
		if f.Format >= cvtFormatCurrent {
			raw := int(binary.LittleEndian.Uint16(b[p+4:]))
			r.CaptureRaw = &raw
			if ms, err := decodeCapturePeriod(uint16(raw)); err == nil {
				r.CapturePeriod = &ms
			}
		}
		p += fixed
		f.Records = append(f.Records, r)
	}
	if count >= 0 && count != len(f.Records) {
		return nil, fmt.Errorf("the header says %d records, the file has %d", count, len(f.Records))
	}
	for i := range f.Records {
		if int(f.Records[i].MapIndex) >= len(f.Records) {
			return nil, fmt.Errorf("record %q has mapIndex %d, outside the %d records", f.Records[i].Name, f.Records[i].MapIndex, len(f.Records))
		}
		f.Records[i].Partner = f.Records[f.Records[i].MapIndex].Name
	}
	return f, nil
}
