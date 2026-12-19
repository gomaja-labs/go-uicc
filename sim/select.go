package sim

import (
	"encoding/binary"
	"slices"
	"strings"

	"github.com/gomaja-labs/go-uicc/apdu"
	"github.com/gomaja-labs/go-uicc/fs"
)

// File identifier selection follows the search order in TS 102 221
// V18.4.0 §§8.4.1 and 11.1.1.2. A sibling EF of the current DF is
// outside this search.
func (s *Card) byID(ch *channel, id fs.FID) *node {
	switch id {
	case fs.MF:
		return s.mf
	case fs.ADF:
		return ch.active
	}
	if n := ch.df.children[id]; n != nil {
		return n
	}
	if p := ch.df.parent; p != nil {
		if p.template.FID == id {
			return p
		}
		if n := p.children[id]; n.directory() {
			return n
		}
	}
	return nil
}

func (s *Card) byPath(ch *channel, c apdu.Command) (*node, apdu.StatusWord) {
	path, err := fs.ParsePath(c.Data)
	if err != nil || path[0] == fs.MF || path[0] == fs.ADF && c.P1 == 9 {
		return nil, apdu.SWBadData
	}
	n := ch.df
	if c.P1 == 8 {
		n = s.mf
		if path[0] == fs.ADF {
			n = ch.active
			path = path[1:]
		}
	}
	for _, part := range path {
		if n == nil {
			return nil, apdu.SWFileNotFound
		}
		n = n.children[part]
		if n != nil && !s.available(ch, n) {
			return nil, apdu.SWConditions
		}
	}
	return n, apdu.SWSuccess
}

// First, next and previous use installation order. Last means the
// most recently active matching application, across resets (§8.5.1.2).
func (s *Card) byName(ch *channel, prefix string, which byte) *node {
	ordered := s.order
	switch which {
	case 1:
		ordered = s.recent
	case 2, 3:
		i := slices.Index(ordered, ch.active)
		if i < 0 || !strings.HasPrefix(string(ch.active.name), prefix) {
			return nil
		}
		if which == 2 {
			ordered = ordered[i+1:]
		} else {
			ordered = ordered[:i]
		}
	}
	for i := range ordered {
		if which == 3 {
			i = len(ordered) - 1 - i
		}
		n := ordered[i]
		if strings.HasPrefix(string(n.name), prefix) {
			return n
		}
	}
	return nil
}

func (s *Card) target(ch *channel, c apdu.Command) (*node, apdu.StatusWord) {
	switch c.P1 {
	case 0, 1:
		if c.P1 == 0 && len(c.Data) == 0 && c.P2 == 12 {
			return s.mf, apdu.SWSuccess
		}
		if len(c.Data) != 2 {
			return nil, apdu.SWWrongLength
		}
		id := fs.FID(binary.BigEndian.Uint16(c.Data))
		if c.P1 == 1 {
			n := ch.df.children[id]
			if !n.directory() {
				return nil, apdu.SWFileNotFound
			}
			return n, apdu.SWSuccess
		}
		return s.byID(ch, id), apdu.SWSuccess
	case 3:
		if len(c.Data) != 0 {
			return nil, apdu.SWWrongLength
		}
		return ch.df.parent, apdu.SWSuccess
	case 4:
		if len(c.Data) < 1 || len(c.Data) > 16 {
			return nil, apdu.SWWrongLength
		}
		return s.byName(ch, string(c.Data), c.P2&3), apdu.SWSuccess
	case 8, 9:
		return s.byPath(ch, c)
	default:
		return nil, apdu.SWBadParameters
	}
}

func (s *Card) selectFile(ch *channel, c apdu.Command) apdu.Response {
	p := c.P2
	if c.P1 == 4 {
		p &^= 0x43
	}
	if p != 4 && p != 12 {
		return status(apdu.SWBadParameters)
	}
	n, sw := s.target(ch, c)
	if sw != apdu.SWSuccess {
		return status(sw)
	}
	if n == nil {
		return status(apdu.SWFileNotFound)
	}
	if !s.available(ch, n) {
		return status(apdu.SWConditions)
	}
	if c.P1 == 4 {
		if c.P2&0x40 != 0 {
			if ch.active != n {
				return status(apdu.SWConditions)
			}
			*ch = channel{df: s.mf}
			n = s.mf
		} else {
			*ch = channel{df: n, active: n}
			if i := slices.Index(s.recent, n); i >= 0 {
				s.recent = slices.Delete(s.recent, i, i+1)
			}
			s.recent = slices.Insert(s.recent, 0, n)
		}
	} else if n.directory() {
		ch.df, ch.ef = n, nil
	} else {
		ch.df, ch.ef = n.parent, n
	}
	ch.record = 0
	if p == 12 {
		return success(nil)
	}
	return success(n.control)
}

// STATUS reports the current directory even when an EF is selected
// (TS 102 221 V18.4.0 §11.1.2, tables 11.8 and 11.9).
func statusCommand(ch *channel, c apdu.Command) apdu.Response {
	if len(c.Data) != 0 {
		return status(apdu.SWWrongLength)
	}
	if c.P1 > 2 {
		return status(apdu.SWBadParameters)
	}
	switch c.P2 {
	case 0:
		return success(ch.df.control)
	case 1:
		if ch.active == nil {
			return status(apdu.SWConditions)
		}
		return success(append([]byte{0x84, byte(len(ch.active.name))}, ch.active.name...))
	case 12:
		return success(nil)
	default:
		return status(apdu.SWBadParameters)
	}
}
