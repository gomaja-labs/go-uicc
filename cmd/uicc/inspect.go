package main

import (
	"errors"
	"fmt"

	"github.com/gomaja-labs/go-uicc/aid"
	"github.com/gomaja-labs/go-uicc/apdu"
	"github.com/gomaja-labs/go-uicc/bertlv"
	"github.com/gomaja-labs/go-uicc/card"
	"github.com/gomaja-labs/go-uicc/cat"
	"github.com/gomaja-labs/go-uicc/ctlv"
	"github.com/gomaja-labs/go-uicc/ef"
	"github.com/gomaja-labs/go-uicc/ef/isim"
	"github.com/gomaja-labs/go-uicc/ef/telecom"
	"github.com/gomaja-labs/go-uicc/ef/uicc"
	"github.com/gomaja-labs/go-uicc/ef/usim"
	"github.com/gomaja-labs/go-uicc/fcp"
	"github.com/gomaja-labs/go-uicc/fs"
)

func inspect(kind string, b []byte) (any, error) {
	switch kind {
	case "apdu":
		c, err := apdu.ParseCommand(b)
		return fields{"case": c.Case(), "channel": apdu.Channel(c.CLA), "cla": fmt.Sprintf("%02X", c.CLA), "ins": fmt.Sprintf("%02X", c.INS), "p1": fmt.Sprintf("%02X", c.P1), "p2": fmt.Sprintf("%02X", c.P2), "lc": len(c.Data), "data": hexString(c.Data), "le": c.Le}, err
	case "response":
		r, err := apdu.ParseResponse(b)
		v := fields{"sw": fmt.Sprintf("%04X", uint16(r.SW)), "status": r.SW.String(), "category": r.SW.Category(), "data": hexString(r.Data)}
		if n := r.SW.Length(); n != 0 {
			v["length"] = n
		}
		if n, ok := r.SW.Retries(); ok {
			v["retries"] = n
		}
		return v, err
	case "atr":
		a, err := card.ParseATR(b)
		if err != nil {
			return nil, err
		}
		var protocols []int
		for _, n := range a.Protocols() {
			protocols = append(protocols, int(n))
		}
		v := fields{"ts": fmt.Sprintf("%02X", a.TS), "groups": a.Groups, "historical": hexString(a.Historical), "protocols": protocols}
		if svc, capabilities, ok := a.UICCData(); ok {
			v["service"] = fmt.Sprintf("%02X", svc)
			v["capabilities"] = hexString(capabilities[:])
		}
		return v, nil
	case "aid":
		a, err := aid.Parse(b)
		return fields{"rid": fmt.Sprintf("%X", a.RID()), "pix": hexString(a.PIX())}, err
	case "tar":
		x, err := aid.ParseTAR(b)
		return fields{"allocation": x.Allocation()}, err
	case "bertlv":
		return bertlv.Parse(b)
	case "ctlv":
		return ctlv.Parse(b)
	case "fcp":
		t, err := fcp.Parse(b)
		if err != nil {
			return nil, err
		}
		structures := map[fcp.Structure]string{fcp.DF: "directory", fcp.Transparent: "transparent", fcp.Cyclic: "cyclic", fcp.LinearFixed: "linear fixed", fcp.BERTLV: "BER-TLV"}
		v := fields{"structure": structures[t.Structure], "shareable": t.Shareable, "lifecycle": t.Lifecycle, "security": t.SecurityAttributes}
		if t.FID != 0 {
			v["fid"] = t.FID.String()
		}
		if len(t.DFName) > 0 {
			v["dfName"] = hexString(t.DFName)
		}
		if t.Structure != fcp.DF {
			v["size"], v["sfi"] = t.FileSize, t.EffectiveSFI()
		}
		if t.IsRecord() {
			v["recordLength"], v["recordCount"] = t.RecordLength, t.RecordCount
		}
		if len(t.Extra) > 0 {
			v["extra"] = t.Extra
		}
		return v, nil
	case "envelope":
		e, err := cat.ParseEnvelope(b)
		if err != nil {
			return nil, err
		}
		v := fields{"tag": fmt.Sprintf("%02X", e.Tag), "objects": e.Objects}
		if address, tpdu, ok := e.SMS(); ok {
			v["address"], v["tpdu"] = hexString(address), hexString(tpdu)
		}
		if id, elapsed, ok := e.Timer(); ok {
			v["timer"], v["elapsed"] = id, elapsed.String()
		}
		return v, nil
	case "proactive":
		p, err := cat.ParseProactive(b)
		if err != nil {
			return nil, err
		}
		v := fields{"details": p.Details, "destination": p.Destination, "objects": p.Objects}
		if opts, e := p.RefreshOptions(); e == nil {
			if len(opts.Networks) > 0 {
				v["networks"] = opts.Networks
			}
			if len(opts.Files) > 0 {
				files := make([]string, len(opts.Files))
				for i, path := range opts.Files {
					files[i] = path.String()
				}
				v["files"] = files
			}
		}
		return v, nil
	case "terminal-response":
		r, err := cat.ParseTerminalResponse(b)
		return fields{"details": r.Details, "result": r.Result, "additional": hexString(r.Additional), "objects": r.Objects}, err
	default:
		return nil, errUsage
	}
}

func infer(id fs.FID) (string, error) {
	switch id {
	case fs.EFIMSI:
		return "", errors.New("6F07 can denote USIM IMSI or ISIM IST, specify usim or isim")
	case fs.EFDIR, fs.EFICCID, fs.EFPL, fs.EFARR:
		return "uicc", nil
	case fs.EFIMPI, fs.EFDOMAIN, fs.EFIMPU, fs.EFPCSCF:
		return "isim", nil
	case fs.EFRMA:
		return "telecom", nil
	default:
		return "usim", nil
	}
}

func fileValue(scope string, id fs.FID, b []byte) (any, error) {
	var file ef.File
	var err error
	if scope == "" {
		scope, err = infer(id)
		if err != nil {
			return nil, err
		}
	}
	switch scope {
	case "usim":
		file, err = usim.Decode(id, b)
	case "isim":
		file, err = isim.Decode(id, b)
	case "uicc":
		file, err = uicc.Decode(id, b)
	case "telecom":
		file, err = telecom.Decode(id, b)
	default:
		return nil, ef.ErrFile
	}
	if err != nil {
		return nil, err
	}
	v := fields{"application": scope, "fid": id.String(), "record": file.Format().Record}
	switch f := file.(type) {
	case interface{ Enabled() []int }:
		v["enabled"] = f.Enabled()
		if table, ok := f.(usim.UST); ok {
			v["smsPP"] = table.Service(usim.ServiceSMSPP)
		}
	case usim.HPPLMN:
		v["minutes"], v["iotPeriod"] = f.Minutes(), f.IoTPeriod().String()
	case usim.AD:
		v["fields"] = struct {
			usim.AD
			Extension string
		}{f, hexString(f.Extension)}
	case usim.SORCMCI:
		rules := make([]fields, len(f.Rules))
		for i, r := range f.Rules {
			rules[i] = fields{"Timer": r.Timer, "Criterion": r.Criterion, "Value": hexString(r.Value)}
		}
		v["fields"] = fields{"Present": f.Present, "Size": f.Size, "Rules": rules}
	case usim.EPSLOCI:
		v["fields"] = f
		v["state"] = map[usim.UpdateStatus]string{0: "updated", 1: "not updated", 2: "roaming not allowed", 7: "uninitialised"}[f.Status.State()]
	case telecom.RMA:
		v["objects"] = f.Objects
	default:
		v["fields"] = f
	}
	return v, nil
}
