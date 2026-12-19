package sim_test

import (
	"context"
	"fmt"
	"log"

	"github.com/gomaja-labs/go-uicc/aid"
	"github.com/gomaja-labs/go-uicc/apdu"
	"github.com/gomaja-labs/go-uicc/card"
	"github.com/gomaja-labs/go-uicc/cat"
	"github.com/gomaja-labs/go-uicc/ef/usim"
	"github.com/gomaja-labs/go-uicc/fcp"
	"github.com/gomaja-labs/go-uicc/fs"
	"github.com/gomaja-labs/go-uicc/sim"
)

func ExampleCard() {
	ctx := context.Background()
	u := sim.New()
	if err := u.AddADF(aid.USIM, nil); err != nil {
		log.Fatal(err)
	}
	file := sim.File{Structure: fcp.Transparent, Data: []byte{0, 0, 0, 8}, Update: sim.Never}
	if err := u.AddFile(aid.USIM, fs.Path{fs.EFUST}, file); err != nil {
		log.Fatal(err)
	}

	session := card.NewSession(u, card.Options{AutoGetResponse: true})
	selectFCP := func(c apdu.Command, err error) fcp.Template {
		if err != nil {
			log.Fatal(err)
		}
		r, err := session.Transmit(ctx, c)
		if err != nil {
			log.Fatal(err)
		}
		if !r.SW.Success() {
			log.Fatal(r.SW)
		}
		t, err := fcp.Parse(r.Data)
		if err != nil {
			log.Fatal(err)
		}
		return t
	}
	selectFCP(apdu.SelectAID(aid.USIM))
	t := selectFCP(apdu.SelectFile(fs.EFUST))
	raw, err := session.ReadBinary(ctx, 0, t.FileSize)
	if err != nil {
		log.Fatal(err)
	}
	ust, err := usim.ParseUST(raw)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%s, %d bytes, SMS-PP available %t\n", t.FID, t.FileSize, ust.Service(usim.ServiceSMSPP))
	// Output:
	// 6F38, 4 bytes, SMS-PP available true
}

func ExampleCard_QueueProactive() {
	ctx := context.Background()
	u := sim.New()
	p, err := cat.Refresh(1, cat.RefreshOptions{
		Mode:  cat.FileChangeNotification,
		Files: []fs.Path{{fs.MF, fs.ADF, fs.EFSPN}},
	})
	if err != nil {
		log.Fatal(err)
	}
	if err = u.QueueProactive(p); err != nil {
		log.Fatal(err)
	}
	exchange := func(c apdu.Command, err error) apdu.Response {
		if err != nil {
			log.Fatal(err)
		}
		r, err := u.Transmit(ctx, c)
		if err != nil {
			log.Fatal(err)
		}
		if !r.SW.Success() {
			log.Fatal(r.SW)
		}
		return r
	}
	status := exchange(apdu.Status(), nil)
	if status.SW.SW1() != 0x91 {
		log.Fatal(status.SW)
	}
	data := exchange(cat.Fetch(status.SW.Length()))
	cmd, err := cat.ParseProactive(data.Data)
	if err != nil {
		log.Fatal(err)
	}
	opts, err := cmd.RefreshOptions()
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(opts.Files)
	// The simulated terminal has no cached files to invalidate.
	reply := exchange(cat.TerminalResponse(cmd.Details, 0, nil))
	fmt.Println(reply.SW)
	// Output:
	// [3F00/7FFF/6F46]
	// 9000 (success)
}
