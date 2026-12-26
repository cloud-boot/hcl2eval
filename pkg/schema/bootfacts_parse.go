package schema

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"slices"
)

// maxErrorDetail is the most bytes of a decoder message an error repeats: that
// message can carry a member name, which the document chose.
const maxErrorDetail = 120

// wireFacts and wireDisk are the document as written. Pointers tell an absent
// member from a zero one.
type wireFacts struct {
	Version *int       `json:"version"`
	Disks   []wireDisk `json:"disks"`
}

type wireDisk struct {
	Segment      *uint16 `json:"segment"`
	Bus          *uint8  `json:"bus"`
	Device       *uint8  `json:"device"`
	Function     *uint8  `json:"function"`
	SizeBytes    *uint64 `json:"size_bytes"`
	SerialPrefix *string `json:"serial_prefix"`
	Boot         bool    `json:"boot"`
}

// ParseBootFacts reads a boot facts document and returns it only if all of it
// is acceptable. A consumer may choose a disk to erase from the result, so
// nothing is skipped, repaired or defaulted.
//
// It refuses: more than MaxBootFactsBytes; anything but one JSON object,
// optionally surrounded by JSON whitespace; invalid UTF-8; an unknown, repeated
// or wrongly cased member; null anywhere; a version other than
// BootFactsVersion; more than MaxBootDisks disks; a disk without segment, bus,
// device, function or size_bytes; a number outside the width of its field; a
// device above 31 or a function above 7; a size of 0; two disks at one address;
// two boot disks; a boot disk with a serial_prefix; any other disk without one;
// a serial_prefix longer than SerialPrefixBytes or outside [A-Za-z0-9._:-].
//
// Two disks sharing a serial prefix are accepted: whoever selects a disk by a
// prefix refuses it when it matches more than one.
//
// An empty list of disks is returned as nil.
func ParseBootFacts(data []byte) (BootFacts, error) {
	if len(data) > MaxBootFactsBytes {
		return BootFacts{}, fmt.Errorf("boot facts: document of %d bytes, more than %d", len(data), MaxBootFactsBytes)
	}
	if err := refuseNull(data); err != nil {
		return BootFacts{}, err
	}
	var w wireFacts
	if err := json.Unmarshal(data, &w, json.RejectUnknownMembers(true)); err != nil {
		return BootFacts{}, decodeError(err)
	}
	if w.Version == nil {
		return BootFacts{}, errors.New("boot facts: no version")
	}
	if *w.Version != BootFactsVersion {
		return BootFacts{}, fmt.Errorf("boot facts: version %d, only %d is known", *w.Version, BootFactsVersion)
	}
	if len(w.Disks) > MaxBootDisks {
		return BootFacts{}, fmt.Errorf("boot facts: %d disks, more than %d", len(w.Disks), MaxBootDisks)
	}
	facts := BootFacts{Version: *w.Version}
	booted := false
	for i := range w.Disks {
		d, err := w.Disks[i].disk()
		if err != nil {
			return BootFacts{}, fmt.Errorf("boot facts: disk %d: %w", i, err)
		}
		if slices.ContainsFunc(facts.Disks, d.sameAddress) {
			return BootFacts{}, fmt.Errorf("boot facts: disk %d: a second disk at one PCI address", i)
		}
		if d.Boot && booted {
			return BootFacts{}, fmt.Errorf("boot facts: disk %d: a second boot disk", i)
		}
		booted = booted || d.Boot
		facts.Disks = append(facts.Disks, d)
	}
	return facts, nil
}

// refuseNull reads the document token by token, because decoding turns a null
// into a zero value. A document has no more tokens than bytes, so the scan is
// bounded by its length and refuses if it has not ended by then.
func refuseNull(data []byte) error {
	dec := jsontext.NewDecoder(bytes.NewReader(data))
	for range len(data) + 1 {
		tok, err := dec.ReadToken()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return decodeError(err)
		}
		if tok.Kind() == 'n' {
			return fmt.Errorf("boot facts: null at byte %d", dec.InputOffset())
		}
	}
	return errors.New("boot facts: the scan for null did not end")
}

// decodeError quotes a bounded part of err and does not wrap it.
func decodeError(err error) error {
	s := err.Error()
	if len(s) > maxErrorDetail {
		s = s[:maxErrorDetail] + "..."
	}
	return fmt.Errorf("boot facts: not a valid document: %q", s)
}

// disk checks one entry on its own.
func (w *wireDisk) disk() (Disk, error) {
	if w.Segment == nil || w.Bus == nil || w.Device == nil || w.Function == nil || w.SizeBytes == nil {
		return Disk{}, errors.New("segment, bus, device, function and size_bytes are all required")
	}
	d := Disk{Segment: *w.Segment, Bus: *w.Bus, Device: *w.Device, Function: *w.Function, SizeBytes: *w.SizeBytes, Boot: w.Boot}
	if d.Device > 31 {
		return Disk{}, fmt.Errorf("device %d is above 31", d.Device)
	}
	if d.Function > 7 {
		return Disk{}, fmt.Errorf("function %d is above 7", d.Function)
	}
	if d.SizeBytes == 0 {
		return Disk{}, errors.New("size_bytes is 0")
	}
	if d.Boot {
		if w.SerialPrefix != nil {
			return Disk{}, errors.New("the boot disk has a serial_prefix")
		}
		return d, nil
	}
	if w.SerialPrefix == nil || *w.SerialPrefix == "" {
		return Disk{}, errors.New("no serial_prefix on a disk that is not the boot disk")
	}
	s := *w.SerialPrefix
	if len(s) > SerialPrefixBytes {
		return Disk{}, fmt.Errorf("serial_prefix of %d bytes, more than %d", len(s), SerialPrefixBytes)
	}
	for i := range len(s) {
		if !serialByte(s[i]) {
			return Disk{}, errors.New("serial_prefix has a byte outside [A-Za-z0-9._:-]")
		}
	}
	d.SerialPrefix = s
	return d, nil
}

func serialByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' ||
		b == '.' || b == '_' || b == ':' || b == '-'
}

func (d Disk) sameAddress(o Disk) bool {
	return d.Segment == o.Segment && d.Bus == o.Bus && d.Device == o.Device && d.Function == o.Function
}
