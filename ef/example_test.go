package ef_test

import (
	"fmt"
	"log"

	"github.com/gomaja-labs/go-uicc/ef"
	"github.com/gomaja-labs/go-uicc/ef/usim"
	"github.com/gomaja-labs/go-uicc/fcp"
	"github.com/gomaja-labs/go-uicc/fs"
)

func ExampleMarshalFor() {
	source, err := usim.ParseHPLMNwAcT([]byte{0x02, 0xf8, 0x51, 0x40, 0})
	if err != nil {
		log.Fatal(err)
	}
	// The destination has three slots. Each holds a PLMN and an access mask.
	target := fcp.Template{
		FID:            fs.EFHPLMNwAcT,
		FileDescriptor: fcp.FileDescriptor{Structure: fcp.Transparent},
		FileSize:       15,
	}
	data, err := ef.MarshalFor(source, target)
	if err != nil {
		log.Fatal(err)
	}
	padded, err := usim.ParseHPLMNwAcT(data)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%X\n", data)
	fmt.Println(len(source.SemanticDiff(padded)))
	padded.Entries[0].AcT |= usim.NGRAN
	fmt.Println(len(source.SemanticDiff(padded)))
	// Output:
	// 02F8514000FFFFFFFFFFFFFFFFFFFF
	// 0
	// 1
}
