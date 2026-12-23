package apdu

import "fmt"

// StatusWord stores SW1 in the high octet. See ISO/IEC 7816-4:2020 §5.6,
// TS 102 221 V18.4.0 §10.2.1 and TS 51.011 V4.15.0 §9.4 (legacy SIM).
type StatusWord uint16

const (
	SWSuccess            StatusWord = 0x9000
	SWBusy               StatusWord = 0x9300
	SWEndOfFile          StatusWord = 0x6282
	SWMoreData           StatusWord = 0x62F1
	SWMoreDataProactive  StatusWord = 0x62F2
	SWResponseAvailable  StatusWord = 0x62F3
	SWInvalidated        StatusWord = 0x6283
	SWWrongLength        StatusWord = 0x6700
	SWChannelUnsupported StatusWord = 0x6881
	SWSMUnsupported      StatusWord = 0x6882
	SWIncompatible       StatusWord = 0x6981
	SWSecurity           StatusWord = 0x6982
	SWBlocked            StatusWord = 0x6983
	SWConditions         StatusWord = 0x6985
	SWNoEF               StatusWord = 0x6986
	SWBadData            StatusWord = 0x6A80
	SWUnsupported        StatusWord = 0x6A81
	SWFileNotFound       StatusWord = 0x6A82
	SWRecordNotFound     StatusWord = 0x6A83
	SWNoSpace            StatusWord = 0x6A84
	SWBadParameters      StatusWord = 0x6A86
	SWNotFound           StatusWord = 0x6A88
	SWOffset             StatusWord = 0x6B00
	SWInstruction        StatusWord = 0x6D00
	SWClass              StatusWord = 0x6E00
	SWTechnical          StatusWord = 0x6F00
)

// Category groups status words by the action expected of a terminal.
type Category string

const (
	Normal            Category = "normal"
	ResponseAvailable Category = "response available"
	CorrectLength     Category = "wrong Le"
	Proactive         Category = "proactive command pending"
	DownloadError     Category = "download error response"
	Busy              Category = "toolkit busy"
	Warning           Category = "warning"
	WrongParameters   Category = "wrong parameters"
	NotAllowed        Category = "command not allowed"
	Failure           Category = "failure"
)

func (s StatusWord) SW1() byte { return byte(s >> 8) }
func (s StatusWord) SW2() byte { return byte(s) }

// Category classifies the status without interpreting response data.
func (s StatusWord) Category() Category {
	switch s {
	case SWSuccess:
		return Normal
	case SWBusy:
		return Busy
	}
	switch s.SW1() {
	case 0x61, 0x9F:
		return ResponseAvailable
	case 0x6C:
		return CorrectLength
	case 0x91:
		return Proactive
	case 0x92:
		return Normal
	case 0x9E:
		return DownloadError
	case 0x62, 0x63:
		return Warning
	case 0x6A, 0x6B:
		return WrongParameters
	case 0x69:
		return NotAllowed
	default:
		return Failure
	}
}

// Success uses the UICC profile (ETSI TS 102 221 V18.4.0 table 10.7).
// 91xx announces a proactive command. 92xx carries transfer information
// (table 11.33). Legacy SIM assigns 9240 a different meaning (3GPP
// TS 51.011 V4.15.0 §9.4.3).
func (s StatusWord) Success() bool {
	switch s.Category() {
	case Normal, Proactive:
		return true
	default:
		return false
	}
}

// MoreData reports pending data, including legacy 9Exx and the warnings in
// ETSI TS 102 221 V18.4.0 table 10.9. The next command depends on the
// procedure (e.g. RETRIEVE DATA §11.3.1.1). Only 61xx is auto-followed.
func (s StatusWord) MoreData() bool {
	switch s {
	case SWMoreData, SWMoreDataProactive, SWResponseAvailable:
		return true
	}
	return s.Category() == ResponseAvailable || s.SW1() == 0x9E
}

// Length decodes SW2 for length-bearing status words, including 00 as 256.
// Zero means the status conveys no byte count.
func (s StatusWord) Length() int {
	switch s.SW1() {
	case 0x61, 0x6C, 0x91, 0x9E, 0x9F:
		return shortLength(s.SW2())
	}
	return 0
}

// Retries reports the counter in 63Cx. Its meaning depends on the instruction.
func (s StatusWord) Retries() (int, bool) {
	if s&0xfff0 != 0x63c0 {
		return 0, false
	}
	return int(s & 15), true
}

var descriptions = map[StatusWord]string{
	SWMoreData: "more data available", SWMoreDataProactive: "more data available and proactive command pending",
	SWResponseAvailable: "response data available",
	SWSuccess:           "success", SWEndOfFile: "end of file", SWInvalidated: "file invalidated",
	SWWrongLength: "wrong length", SWChannelUnsupported: "logical channel not supported",
	SWSMUnsupported: "secure messaging not supported", SWIncompatible: "incompatible file structure",
	SWSecurity: "security status not satisfied", SWBlocked: "authentication method blocked",
	SWConditions: "conditions of use not satisfied", SWNoEF: "no EF selected",
	SWBadData: "invalid command data", SWUnsupported: "function not supported",
	SWFileNotFound: "file not found", SWRecordNotFound: "record not found", SWNoSpace: "insufficient memory",
	SWBadParameters: "invalid parameters", SWNotFound: "referenced data not found",
	SWOffset: "invalid offset", SWInstruction: "instruction not supported", SWClass: "class not supported",
	SWTechnical: "technical problem",
}

func (s StatusWord) String() string {
	label, ok := descriptions[s]
	if !ok {
		label = string(s.Category())
	}
	return fmt.Sprintf("%04X (%s)", uint16(s), label)
}

// StatusError retains a status requiring caller action, including a pending FETCH.
type StatusError struct{ SW StatusWord }

func (e *StatusError) Error() string { return "card returned " + e.SW.String() }
