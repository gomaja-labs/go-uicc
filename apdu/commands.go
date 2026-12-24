package apdu

import (
	"bytes"

	"github.com/gomaja-labs/go-uicc/aid"
	"github.com/gomaja-labs/go-uicc/fs"
)

// Instruction bytes per ETSI TS 102 221 V18.4.0 table 10.5.
const (
	INSSelect           byte = 0xa4
	INSStatus           byte = 0xf2
	INSReadBinary       byte = 0xb0
	INSUpdateBinary     byte = 0xd6
	INSReadRecord       byte = 0xb2
	INSUpdateRecord     byte = 0xdc
	INSGetResponse      byte = 0xc0
	INSManageChannel    byte = 0x70
	INSEnvelope         byte = 0xc2
	INSFetch            byte = 0x12
	INSTerminalResponse byte = 0x14
)

// UICC Lc and Le are single octets (ETSI TS 102 221 V18.4.0 §§10.1.4,
// 10.1.6 and 12.1.1.2). Generic Command supports extended ISO lengths.
func read(cla, ins, p1, p2 byte, le int) (Command, error) {
	if le < 1 || le > 256 {
		return Command{}, ErrLength
	}
	return Command{CLA: cla, INS: ins, P1: p1, P2: p2, Le: le}, nil
}

func update(ins, p1, p2 byte, data []byte) (Command, error) {
	if len(data) == 0 || len(data) > 255 {
		return Command{}, ErrLength
	}
	return Command{INS: ins, P1: p1, P2: p2, Data: bytes.Clone(data)}, nil
}

// SELECT requests the FCP (TS 102 221 V18.4.0 §11.1.1.2).
func selectFCP(p1 byte, data []byte) Command {
	return Command{INS: INSSelect, P1: p1, P2: 4, Data: data, Le: 256}
}

// SelectFile requests an FCP by file identifier (ETSI TS 102 221 V18.4.0
// §§8.4.1, 11.1.1.2).
func SelectFile(id fs.FID) (Command, error) {
	if !id.Valid() {
		return Command{}, ErrParameters
	}
	return selectFCP(0, []byte{byte(id >> 8), byte(id)}), nil
}

// SelectAID selects the first match for a full or partial AID and requests
// its FCP (ETSI TS 102 221 V18.4.0 §§8.5, 11.1.1.2).
func SelectAID(id aid.AID) (Command, error) {
	if !id.Valid() {
		return Command{}, aid.ErrLength
	}
	return selectFCP(4, id.Bytes()), nil
}

// SelectPath uses an explicit MF or ADF prefix for absolute paths, and
// current DF otherwise. MF is omitted on the wire (§8.4.2).
func SelectPath(p fs.Path) (Command, error) {
	if !p.Valid() {
		return Command{}, fs.ErrPath
	}
	mode := byte(9)
	if p[0] == fs.MF || p[0] == fs.ADF {
		mode = 8
	}
	if p[0] == fs.MF {
		p = p[1:]
	}
	// TS 102 221 V18.4.0 §§10.1.4, 11.1.1.2 use short Lc for SELECT.
	if len(p) > 255/2 {
		return Command{}, ErrLength
	}
	b, err := p.MarshalBinary()
	if err != nil {
		return Command{}, err
	}
	return selectFCP(mode, b), nil
}

// ReadBinary and UpdateBinary use the 15-bit offset in TS 102 221
// V18.4.0 §§11.1.3–4. SFI addressing instead has an 8-bit offset.
func ReadBinary(offset, le int) (Command, error) {
	if offset < 0 || offset > 0x7fff {
		return Command{}, ErrParameters
	}
	return read(0, INSReadBinary, byte(offset>>8), byte(offset), le)
}

// UpdateBinary writes a copy of data at a direct offset (ETSI TS 102 221
// V18.4.0 §11.1.4).
func UpdateBinary(offset int, data []byte) (Command, error) {
	if offset < 0 || offset > 0x7fff {
		return Command{}, ErrParameters
	}
	return update(INSUpdateBinary, byte(offset>>8), byte(offset), data)
}

// ReadBinarySFI implicitly selects a file and reads from an eight-bit
// offset (ETSI TS 102 221 V18.4.0 §§8.4.3, 11.1.3).
func ReadBinarySFI(s fs.SFI, offset, le int) (Command, error) {
	if !s.Valid() || offset < 0 || offset > 255 {
		return Command{}, ErrParameters
	}
	return read(0, INSReadBinary, 128|byte(s), byte(offset), le)
}

// UpdateBinarySFI implicitly selects a file and writes at an eight-bit
// offset (ETSI TS 102 221 V18.4.0 §§8.4.3, 11.1.4).
func UpdateBinarySFI(s fs.SFI, offset int, data []byte) (Command, error) {
	if !s.Valid() || offset < 0 || offset > 255 {
		return Command{}, ErrParameters
	}
	return update(INSUpdateBinary, 128|byte(s), byte(offset), data)
}

// RecordMode encodes table 11.11 in TS 102 221 V18.4.0 §§11.1.5–6.
type RecordMode byte

const (
	Next     RecordMode = 2
	Previous RecordMode = 3
	Absolute RecordMode = 4 // number zero denotes the current record
)

// RecordRef selects a record by absolute number or relative to the record
// pointer. Next and Previous require Number zero.
type RecordRef struct {
	SFI    fs.SFI // zero uses the selected EF
	Number byte
	Mode   RecordMode
}

func (r RecordRef) Valid() bool {
	if r.SFI != 0 && !r.SFI.Valid() {
		return false
	}
	switch r.Mode {
	case Next, Previous:
		return r.Number == 0
	case Absolute:
		return r.Number != 255
	default:
		return false
	}
}

// Read builds READ RECORD for this reference (ETSI TS 102 221 V18.4.0
// §11.1.5).
func (r RecordRef) Read(le int) (Command, error) {
	if !r.Valid() {
		return Command{}, ErrParameters
	}
	return read(0, INSReadRecord, r.Number, byte(r.SFI)<<3|byte(r.Mode), le)
}

// Update builds UPDATE RECORD from a copy of the complete record (ETSI TS
// 102 221 V18.4.0 §11.1.6).
func (r RecordRef) Update(data []byte) (Command, error) {
	if !r.Valid() {
		return Command{}, ErrParameters
	}
	return update(INSUpdateRecord, r.Number, byte(r.SFI)<<3|byte(r.Mode), data)
}

// ReadRecord requests an absolute record in the selected file. Zero
// addresses the current record.
func ReadRecord(number byte, le int) (Command, error) {
	return RecordRef{Mode: Absolute, Number: number}.Read(le)
}

// UpdateRecord writes an absolute record in the selected file. Zero
// addresses the current record.
func UpdateRecord(number byte, data []byte) (Command, error) {
	return RecordRef{Mode: Absolute, Number: number}.Update(data)
}

// Status requests the current DF's FCP without a state indication (§11.1.2).
func Status() Command { return Command{CLA: 0x80, INS: INSStatus, Le: 256} }

// GetResponse retrieves a pending response (§12.1.1).
func GetResponse(le int) (Command, error) { return read(0, INSGetResponse, 0, 0, le) }

// OpenChannel requests assignment by the UICC (§11.1.17).
func OpenChannel() Command { return Command{INS: INSManageChannel, Le: 1} }

// CloseChannel requests closure of a non-basic channel from channel zero
// (ETSI TS 102 221 V18.4.0 §11.1.17).
func CloseChannel(ch int) (Command, error) {
	if ch < 1 || ch > 19 {
		return Command{}, ErrChannel
	}
	return Command{INS: INSManageChannel, P1: 128, P2: byte(ch)}, nil
}
