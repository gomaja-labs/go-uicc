package sim

import (
	"github.com/gomaja-labs/go-uicc/apdu"
	"github.com/gomaja-labs/go-uicc/fcp"
	"github.com/gomaja-labs/go-uicc/fs"
)

// An SFI implicitly selects a direct child and starts with an undefined
// record pointer (§8.4.3). No failed operation advances a pointer.
func (s *Card) resolve(ch *channel, sid fs.SFI, record, write bool) (*node, apdu.StatusWord) {
	n := ch.ef
	if sid != 0 {
		if !sid.Valid() {
			return nil, apdu.SWBadParameters
		}
		n = ch.df.short[sid]
		if n == nil {
			return nil, apdu.SWFileNotFound
		}
		if !s.available(ch, n) {
			return nil, apdu.SWConditions
		}
	}
	if n == nil {
		return nil, apdu.SWNoEF
	}
	if n.template.IsRecord() != record {
		return nil, apdu.SWIncompatible
	}
	access := n.read
	if write {
		access = n.update
	}
	if !access.allows(s.verified) {
		return nil, apdu.SWSecurity
	}
	return n, apdu.SWSuccess
}

func validIO(c apdu.Command, write bool) bool {
	if write {
		return len(c.Data) > 0 && c.Le == 0
	}
	return len(c.Data) == 0 && c.Le > 0
}

// TS 102 221 V18.4.0 §§11.1.3–4. Check the full UPDATE range before
// copying. A short read returns its prefix and the 6282 warning.
func (s *Card) binary(ch *channel, c apdu.Command) apdu.Response {
	write := c.INS == apdu.INSUpdateBinary
	if !validIO(c, write) {
		return status(apdu.SWWrongLength)
	}
	var sid fs.SFI
	offset := int(c.P1)<<8 | int(c.P2)
	if c.P1&128 != 0 {
		sid = fs.SFI(c.P1 & 31)
		if c.P1&0x60 != 0 || !sid.Valid() {
			return status(apdu.SWBadParameters)
		}
		offset = int(c.P2)
	}
	n, sw := s.resolve(ch, sid, false, write)
	if sw != apdu.SWSuccess {
		return status(sw)
	}
	if offset >= len(n.data) || len(c.Data) > len(n.data)-offset {
		return status(apdu.SWOffset)
	}
	if sid != 0 {
		ch.ef, ch.record = n, 0
	}
	if write {
		copy(n.data[offset:], c.Data)
		return success(nil)
	}
	data := n.data[offset:]
	if c.Le > len(data) {
		return apdu.Response{Data: data, SW: apdu.SWEndOfFile}
	}
	return success(data[:c.Le])
}

func recordNumber(ref apdu.RecordRef, current, count int, cyclic bool) int {
	switch ref.Mode {
	case apdu.Next:
		if current == count && cyclic {
			return 1
		}
		return current + 1
	case apdu.Previous:
		if current == 0 || current == 1 && cyclic {
			return count
		}
		return current - 1
	default:
		if ref.Number == 0 {
			return current
		}
		return int(ref.Number)
	}
}

// TS 102 221 V18.4.0 §§11.1.5–6. Only relative access changes the
// record pointer, apart from the implicit selection performed by SFI.
func (s *Card) record(ch *channel, c apdu.Command) apdu.Response {
	write := c.INS == apdu.INSUpdateRecord
	if !validIO(c, write) {
		return status(apdu.SWWrongLength)
	}
	ref := apdu.RecordRef{Number: c.P1, SFI: fs.SFI(c.P2 >> 3), Mode: apdu.RecordMode(c.P2 & 7)}
	if !ref.Valid() {
		return status(apdu.SWBadParameters)
	}
	n, sw := s.resolve(ch, ref.SFI, true, write)
	if sw != apdu.SWSuccess {
		return status(sw)
	}
	width, count := n.template.RecordLength, n.template.RecordCount
	cyclic := n.template.Structure == fcp.Cyclic
	if write && cyclic && ref.Mode != apdu.Previous {
		return status(apdu.SWBadParameters)
	}
	if write && len(c.Data) != width {
		return status(apdu.SWWrongLength)
	}
	if !write && c.Le != width {
		return status(lengthSW(0x6c00, width))
	}
	current := ch.record
	if ref.SFI != 0 {
		current = 0
	}
	i := recordNumber(ref, current, count, cyclic)
	if i < 1 || i > count {
		return status(apdu.SWRecordNotFound)
	}
	if write && cyclic {
		s.rotate(n)
		i = 1
	}
	ch.ef = n
	if ref.Mode == apdu.Absolute {
		ch.record = current
	} else {
		ch.record = i
	}
	data := n.data[(i-1)*width : i*width]
	if !write {
		return success(data)
	}
	copy(data, c.Data)
	return success(nil)
}

// A PREVIOUS update of a cyclic EF replaces the oldest record and
// makes it number one. Retain the other channels' physical pointers.
func (s *Card) rotate(n *node) {
	copy(n.data[n.template.RecordLength:], n.data)
	for _, ch := range s.channels {
		if ch != nil && ch.ef == n && ch.record != 0 {
			ch.record = ch.record%n.template.RecordCount + 1
		}
	}
}
