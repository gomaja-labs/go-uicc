package usim

import (
	"github.com/gomaja-labs/go-uicc/ef"
	"github.com/gomaja-labs/go-uicc/fs"
)

// Decode selects a codec by FID in ADF_USIM or DF_5GS. Supply one
// complete record for record-structured files.
func Decode(id fs.FID, b []byte) (ef.File, error) {
	switch id {
	case fs.EFIMSI:
		return ParseIMSI(b)
	case fs.EFAD:
		return ParseAD(b)
	case fs.EFUST:
		return ParseUST(b)
	case fs.EFEST:
		return ParseEST(b)
	case fs.EFHPPLMN:
		return ParseHPPLMN(b)
	case fs.EFPLMNwAcT:
		return ParsePLMNwAcT(b)
	case fs.EFOPLMNwAcT:
		return ParseOPLMNwAcT(b)
	case fs.EFHPLMNwAcT:
		return ParseHPLMNwAcT(b)
	case fs.EFFPLMN:
		return ParseFPLMN(b)
	case fs.EFEHPLMN:
		return ParseEHPLMN(b)
	case fs.EFEHPLMNPI:
		return ParseEHPLMNPI(b)
	case fs.EFLRPLMNSI:
		return ParseLRPLMNSI(b)
	case fs.EFSPN:
		return ParseSPN(b)
	case fs.EFPNN:
		return ParsePNN(b)
	case fs.EFOPL:
		return ParseOPL(b)
	case fs.EFMSISDN:
		return ParseMSISDN(b)
	case fs.EFSMSP:
		return ParseSMSP(b)
	case fs.EFACL:
		return ParseACL(b)
	case fs.EFNASCONFIG:
		return ParseNASConfig(b)
	case fs.EFLOCI:
		return ParseLOCI(b)
	case fs.EFPSLOCI:
		return ParsePSLOCI(b)
	case fs.EFEPSLOCI:
		return ParseEPSLOCI(b)
	case fs.EF5GS3GPPLOCI:
		return Parse5GS3GPPLOCI(b)
	case fs.EFUACAIC:
		return ParseUACAIC(b)
	case fs.EFSORCMCI:
		return ParseSORCMCI(b)
	default:
		return nil, ef.ErrFile
	}
}
