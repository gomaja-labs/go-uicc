// Package sim provides a deterministic, in-memory UICC for exercising
// terminal code without a reader. New starts with the MF selected on
// the basic logical channel (ETSI TS 102 221 V18.4.0 §8.4.0).
package sim

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/gomaja-labs/go-uicc/aid"
	"github.com/gomaja-labs/go-uicc/apdu"
	"github.com/gomaja-labs/go-uicc/bertlv"
	"github.com/gomaja-labs/go-uicc/fcp"
	"github.com/gomaja-labs/go-uicc/fs"
)

var (
	ErrFile      = errors.New("sim: invalid file or parent")
	ErrDuplicate = errors.New("sim: duplicate file, short identifier or application")
)

// Access codes are the compact security conditions of TS 102 221
// V18.4.0 §9.2.5. Verified is set explicitly by the test fixture.
type Access byte

const (
	Always   Access = 0
	Verified Access = 0x10
	Never    Access = 0xff
)

func (a Access) valid() bool               { return a == Always || a == Verified || a == Never }
func (a Access) allows(verified bool) bool { return a == Always || a == Verified && verified }

// File defines a DF or an EF at installation. Data contains the whole
// EF, with records concatenated in increasing record-number order.
// Files are shareable and readable/writable by default. SFI zero uses
// the FID-derived default unless NoSFI is set.
type File struct {
	Structure    fcp.Structure
	Data         []byte
	RecordLength int
	SFI          fs.SFI
	NoSFI        bool
	Read, Update Access
	Exclusive    bool
}

type node struct {
	parent       *node
	name         aid.AID
	app          Application
	children     map[fs.FID]*node
	short        [31]*node
	template     fcp.Template
	control      []byte
	data         []byte
	read, update Access
}

func (n *node) directory() bool { return n != nil && n.template.Structure == fcp.DF }

// The ADF uses a DF name in place of an assigned FID. Only MF carries
// the mandatory UICC characteristics byte (§11.1.1.3.1, table 11.3).
func directory(id fs.FID, name aid.AID, exclusive bool) *node {
	t := fcp.Template{
		FileDescriptor: fcp.FileDescriptor{Structure: fcp.DF, Shareable: !exclusive, DataCoding: 0x21},
		FID:            id, DFName: name.Bytes(), Lifecycle: fcp.Activated,
		SecurityAttributes: bertlv.TLV{Tag: 0x8c, Value: []byte{0x7f, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}},
		PINStatus:          []byte{0x90, 1, 0x80, 0x83, 1, 1},
	}
	if id == fs.MF {
		// TS 102 221 V18.4.0 §11.1.1.4.6.8. No TERMINAL CAPABILITY.
		t.Proprietary = []bertlv.TLV{
			{Tag: 0x80, Value: []byte{0x71}},
			{Tag: 0x87, Value: []byte{0}},
		}
	}
	return &node{name: name, template: t, children: make(map[fs.FID]*node)}
}

func newFile(id fs.FID, v File) (*node, error) {
	if !v.Read.valid() || !v.Update.valid() {
		return nil, ErrFile
	}
	if v.Structure == fcp.DF {
		if len(v.Data) != 0 || v.RecordLength != 0 || v.SFI != 0 || v.NoSFI || v.Read != Always || v.Update != Always {
			return nil, ErrFile
		}
		return directory(id, "", v.Exclusive), nil
	}
	d := fcp.FileDescriptor{Structure: v.Structure, Shareable: !v.Exclusive, DataCoding: 0x21, RecordLength: v.RecordLength}
	if d.IsRecord() {
		if v.RecordLength <= 0 || len(v.Data)%v.RecordLength != 0 {
			return nil, ErrFile
		}
		d.RecordCount = len(v.Data) / v.RecordLength
	} else if v.Structure != fcp.Transparent || len(v.Data) == 0 || len(v.Data) > 0x8000 {
		return nil, ErrFile
	}
	t := fcp.Template{
		FileDescriptor: d, FID: id, FileSize: len(v.Data), SFI: v.SFI, NoSFI: v.NoSFI, Lifecycle: fcp.Activated,
		SecurityAttributes: bertlv.TLV{Tag: 0x8c, Value: []byte{3, byte(v.Update), byte(v.Read)}},
	}
	if err := t.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrFile, err)
	}
	return &node{template: t, data: bytes.Clone(v.Data), read: v.Read, update: v.Update}, nil
}

func (n *node) encode() error {
	b, err := n.template.MarshalBinary()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrFile, err)
	}
	n.control = b
	return nil
}

// AddADF installs an application in selection order. A nil implementation
// provides the file commands alone.
func (s *Card) AddADF(id aid.AID, impl Application) error {
	if !id.Valid() {
		return aid.ErrLength
	}
	s.lock()
	defer s.unlock()
	if s.apps[id] != nil {
		return ErrDuplicate
	}
	n := directory(0, id, false)
	if err := n.encode(); err != nil {
		return err
	}
	n.parent = s.mf
	n.app = impl
	s.apps[id] = n
	s.order = append(s.order, n)
	return nil
}

// AddFile installs a new file without changing any selection. With an
// empty application the path starts at MF. Otherwise it starts at the
// named ADF. The corresponding root FID is optional. Parents must exist.
func (s *Card) AddFile(application aid.AID, path fs.Path, file File) error {
	if !path.Valid() {
		return fs.ErrPath
	}
	s.lock()
	defer s.unlock()
	parent, root := s.mf, fs.MF
	if application != "" {
		parent, root = s.apps[application], fs.ADF
		if parent == nil {
			return ErrFile
		}
	}
	if path[0] == root {
		path = path[1:]
	}
	if len(path) == 0 || path[0] == fs.MF || path[0] == fs.ADF {
		return fs.ErrPath
	}
	for _, part := range path[:len(path)-1] {
		parent = parent.children[part]
		if !parent.directory() {
			return ErrFile
		}
	}
	id := path[len(path)-1]
	if s.conflict(parent, id) {
		return ErrDuplicate
	}
	n, err := newFile(id, file)
	if err != nil {
		return err
	}
	sid := n.template.EffectiveSFI()
	if sid != 0 && parent.short[sid] != nil {
		return ErrDuplicate
	}
	if err = n.encode(); err != nil {
		return err
	}
	n.parent = parent
	parent.children[id] = n
	if sid != 0 {
		parent.short[sid] = n
	}
	return nil
}

// TS 102 221 V18.4.0 §8.3 rules out ambiguities among the current
// directory's children, its parent and its parent's children. Check both
// directions so the order in which the fixture is built does not matter.
func (s *Card) conflict(parent *node, id fs.FID) bool {
	if parent.template.FID == id || parent.children[id] != nil {
		return true
	}
	if p := parent.parent; p != nil && (p.template.FID == id || p.children[id] != nil) {
		return true
	}
	for _, child := range parent.children {
		if child.children[id] != nil {
			return true
		}
	}
	if parent == s.mf {
		for _, adf := range s.order {
			if adf.children[id] != nil {
				return true
			}
		}
	}
	return false
}

// SetVerified sets the single simulated PIN from an open channel.
// All channels share its state (ETSI TS 102 221 V18.4.0 §9.4.4).
// It survives selection and channel closure until cleared or reset.
// Separate application and local PIN references are outside this model.
func (s *Card) SetVerified(number int, verified bool) error {
	s.lock()
	defer s.unlock()
	if number < 0 || number >= len(s.channels) || s.channels[number] == nil {
		return apdu.ErrChannel
	}
	s.verified = verified
	return nil
}

// §8.8 requires exclusive access for the current unshareable file.
func (s *Card) available(ch *channel, n *node) bool {
	if n.template.Shareable {
		return true
	}
	for _, other := range s.channels {
		if other != nil && other != ch && (other.df == n || other.ef == n) {
			return false
		}
	}
	return true
}
