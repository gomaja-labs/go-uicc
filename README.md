# go-uicc

Read, build and inspect UICC commands and card files in Go. The module includes a
stateful software card and a modem transport. It uses the Go 1.26 standard
library only and builds with `CGO_ENABLED=0`. Import the packages you need
under `github.com/gomaja-labs/go-uicc`.

## Inspect a capture

Run the offline decoder from the repository root. Each invocation accepts one
complete object and writes one JSON document.

```sh
go run ./cmd/uicc apdu 00B0000000
go run ./cmd/uicc response 6C00
go run ./cmd/uicc fcp 62178202412183022FE28A01058B032F06018002000A880110
go run ./cmd/uicc ef usim 6F38 9EFFBF1DFFBE0083410310010400007E
go run ./cmd/uicc envelope D10E8202838106039121F38B030001FF
printf '05\n' | go run ./cmd/uicc ef usim 6F31 -
```

The last command reads one byte of EF_HPPLMN. The ordinary search period is
30 minutes. The IoT profile uses a different scale.

```json
{
  "hex": "05",
  "kind": "ef",
  "value": {
    "application": "usim",
    "fid": "6F31",
    "iotPeriod": "10h0m0s",
    "minutes": 30,
    "record": false
  }
}
```

Other inspectors are `atr`, `aid`, `tar`, `bertlv`, `ctlv`, `proactive` and
`terminal-response`. For a toolkit object, pass the data field alone. For a
complete command including the CLA and INS, use `apdu`. For an EF, pass
`ef [uicc|usim|isim|telecom] FID HEX`. Supply the entire transparent file
or one record. Specify the application for `6F07`, which denotes USIM IMSI
or ISIM IST.

Hex input can contain spaces, tabs or line breaks. The decoder accepts at most
65,544 decoded bytes and 262,176 input bytes. Errors go to standard error
with a nonzero exit status. The output includes the full input in uppercase
hex. TLV tags and byte strings also use uppercase hex, including objects
nested inside an EF. A comprehension object reports `required` separately
from its tag number. Treat both the input and decoded output as potentially
sensitive.

## Read the service table

Service numbers are one-based. Service 28 is bit 4 of the fourth byte.

```go
package main

import (
	"encoding/hex"
	"fmt"
	"log"

	"github.com/gomaja-labs/go-uicc/ef/usim"
)

func main() {
	data, err := hex.DecodeString("9EFFBF1DFFBE0083410310010400007E")
	if err != nil {
		log.Fatal(err)
	}
	table, err := usim.ParseUST(data)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(table.Service(usim.ServiceSMSPP)) // true
}
```

Before provisioning, call `table.ValidateProvisioning(isimPresent)` for a
UST or `enabled.ValidateProvisioning()` for an EST. Encoding checks new
and edited tables, except for rules that depend on the presence of an ISIM.
A table read from a card can be re-encoded unchanged even if validation fails.

For the complete SELECT, FCP and READ BINARY sequence, run the
[simulator examples](sim/example_test.go). The second example handles a
REFRESH through FETCH and TERMINAL RESPONSE. The
[EF example](ef/example_test.go) sizes a network list for a new file and
compares its contents before and after a change.

```sh
go test -run '^Example' -v ./sim ./ef
```

## Package guide

| Package | Use |
| --- | --- |
| [apdu](apdu) | Command and response framing, seven APDU cases, logical channels 0–19, typed file commands and status words |
| [bertlv](bertlv), [ctlv](ctlv) | Ordered BER objects and comprehension TLVs, with separate comprehension-required flags |
| [aid](aid), [fs](fs), [fcp](fcp) | Application and toolkit references, paths, short identifiers, file descriptors, security attributes and record sizes |
| [ef](ef) | Service bits, BCD, GSM and UCS-2 strings, FCP-aware encoding and semantic comparisons |
| [ef/uicc](ef/uicc), [ef/usim](ef/usim), [ef/isim](ef/isim), [ef/telecom](ef/telecom) | Application-specific `Decode` functions and typed file parsers |
| [cat](cat) | SMS-PP, event and timer envelopes, proactive commands, REFRESH, bearer-independent channels and terminal responses |
| [card](card) | Transport interface, session procedures, logical channel lifetime, chunked transfers and ATRs |
| [transport/at](transport/at) | CSIM, CRSM, CCHO, CGLA and CCHC over a stream or a modem driver's command interface |
| [sim](sim) | In-memory MF, DF, ADF and EF hierarchy, four logical channels and pluggable handlers |

The [standards map](docs/standards.md) lists each file by application,
identifier, structure and clause. It also explains the hardware vectors and
the limits of each profile.

## Working with wire data

* `apdu.Command.Le` is a byte count. Zero omits Le, 256 encodes as short
  `00` and 65,536 as extended `0000`. Set `Extended` to retain extended
  framing for a smaller command. `WithChannel` rejects a class conversion
  that would lose a secure messaging indication. The UICC binary, record and
  GET RESPONSE constructors use short lengths (Lc up to 255, Le up to 256).
* `bertlv.Parse` accepts definite lengths. The defaults cap depth at 32,
  the tree at 65,536 objects, and both input and individual values at
  16 MiB. `ParseWithLimits` can enable constructed indefinite lengths.
  The encoder always emits minimal definite lengths. Use `ParsePadded`
  for terminal `FF` padding. BER tag numbers below 31 must use one octet.
  Both TLV packages keep object order and duplicates.
* CAT envelopes and proactive commands allow up to 255 bytes of BER value.
  The encoded tag and length also count toward the 255-byte ENVELOPE
  command limit and the 256-byte FETCH response limit.
* `fcp.Parse` decodes the `62` template. `ContentSize` returns one record
  length or the whole transparent file size. `EffectiveSFI` distinguishes
  an omitted short identifier from an explicitly empty one. The MF requires
  proprietary tags `80` and `87`. BER-TLV EFs require `83`, `84` and `85`.
* In `usim.MSISDN`, `Capability` and `Extension` are optional byte pointers.
  Use `nil` for unused references (wire `FF`) and record numbers 1–254
  otherwise. Alphanumeric SMSP destinations require TON/NPI `D0`. A received
  reserved numbering plan is preserved while that destination is unchanged.
* Call `MarshalBinary` to re-encode a parsed EF and `ef.MarshalFor` to check
  the target FID, structure, size and slot alignment before an update.
  The latter fills spare service bits with zero and unused file space with
  the file-specific padding. It never truncates data. A decoded `Size`
  retains the original capacity. Set it to the new capacity when an edit
  needs more space.
* `ef.Diff` compares decoded values and ignores padding and alternate
  encodings where the codec defines them. Network selector order matters.
  Compare encoded bytes separately when exact representation matters.

## Session and modem behavior

Implement `card.Transmitter` to exchange one command at a time. Use one
`card.NewSession(link, card.Options{})` per card. A nil transport error
means a response arrived. Inspect `r.SW` even on a successful exchange.
The UICC success statuses are `9000`, `91xx` and `92xx`. A `91xx` requests
a FETCH on the basic channel. A `92xx` carries transfer information in SW2.
Legacy SIM interprets `9240` as a memory problem. A caller using that
profile must check the raw status. The session leaves toolkit handling to
the caller.

Both follow-up options default to off.

* `AutoGetResponse` follows `61xx` on the same logical channel for plain,
  unchained commands. The defaults allow 256 continuations and 65,536
  accumulated bytes. `9Exx` and `9Fxx` are returned to the caller.
  Warnings `62F1`–`62F3` also report `MoreData()`, with `Length()` zero.
  The caller chooses the next command for the active procedure.
* `RetryReadOnly` allows one `6Cxx` length correction for eligible plain
  reads, GET RESPONSE and non-indicating STATUS. It skips SFI selection,
  relative records, SELECT, FETCH, channel management and updates.

The session serializes each procedure, including continuations or chunks.
For a sequence of separate calls, `card.Reserve(ctx, tx, fn)` holds the
physical card across all channels sharing the session or AT modem. Inside
`fn`, use only the supplied transmitter. Calling the original handle waits
for release and can block until its context expires. Nested reservations on
the supplied handle run immediately. After release, its `Transmit` returns
`card.ErrReleased`. Over AT the baseband can still send its own card traffic.

If `tx` lacks `card.Reserver`, the callback receives `tx` and the caller must
serialize access. A wrapper that embeds `*card.Session` and overrides
`Transmit` must also implement `Reserve` to apply the override to the reserved
handle. Otherwise the inherited method bypasses the override.

Use `card.T0(tx)` only for raw T=0 links that expose procedure statuses.
Leave both session options off. The adapter reserves the card while it
corrects lengths and retrieves data for short APDUs. A transport that
already returns complete responses could receive a stray GET RESPONSE
after a case 4 warning.

For callers that require `9000`, `card.Proactive(tx, pending)` maps `91xx`
to `9000`. The optional callback should only record the FETCH length
(`00` means 256). When using both adapters, use
`card.Proactive(card.T0(tx), pending)` so T=0 sees the original status.
Send FETCH and TERMINAL RESPONSE on the basic channel after the reservation
ends. Both adapters forward reservations.

`OpenChannel` issues MANAGE CHANNEL. Use the resulting handle for commands
and close it when finished.
Raw `Session.Transmit` calls cannot use a leased channel. A handle cannot
be reused after a successful close or a lost close response. Cancellation
before transport dispatch leaves the handle open for another close. If the card or
modem assigns a duplicate ID, the manager retires the old handle, attempts
one close and reports the duplicate even if cleanup fails.

`ReadBinary` and `UpdateBinary` preflight a 15-bit direct address range.
Default chunks hold 256 bytes for reads and 255 for writes. During these
transfers, `63Cx` acknowledges completion after internal card retries.
No chunk is replayed for that warning. For VERIFY PIN the same code means
verification failed with `x` attempts left. A failed transfer returns the
prefix read or the count of acknowledged bytes. An interrupted
write may already have reached the card. Check the file before deciding how
to recover. On `91xx`, both helpers return the completed data or count and
an `*apdu.StatusError`, even for the final chunk. Use `SW.Length()` for FETCH.
Handle the pending command before resuming at the first unconfirmed byte.
Use `Transmit` when every intermediate status is needed.

For modems, `at.New(rw)` uses a dedicated `io.ReadWriter` with verbose
results and an optional echo. The caller configures and closes the stream.
Cancellation can interrupt blocked I/O on streams with working deadlines.
Set driver timeouts otherwise. A partial exchange can leave the stream out
of sync. Reset the connection and construct a fresh modem on `at.ErrDesynced`.
Use `at.NewModem(commander)` if a driver already separates unsolicited lines.

`Modem.Transmit` uses CSIM on the basic channel. `Modem.CRSM` sends restricted
file operations. For logical access use `Modem.OpenChannel(ctx, id)`, then
the returned handle's `Transmit` and `Close`. The modem maps its opaque
CCHO session ID to a logical channel. Supply a channel-zero CLA to CGLA.
Keep the selected slot fixed for the lifetime of the modem.

## Simulator boundaries

`sim.New` starts with only MF selected on channel zero. Add applications
with `AddADF` and install parent directories before their children with
`AddFile`. Use an empty application ID for the MF tree. A record file stores
concatenated records and a record length. Access defaults to `sim.Always`.
Use `sim.Never` or `sim.Verified` for permission tests. Calling
`SetVerified(0, true)` from channel zero verifies the simulated PIN for all
channels, including channels opened later. The first argument must identify
an open channel. Pass `false` to clear verification across the card.
`Reset` retains installed content and clears verification, selections and
toolkit state.

`sim.Application` receives commands outside the built-in set in its selected
application. `SetSecurityDomain` registers a card-wide ENVELOPE handler.
Callbacks may call `QueueProactive`. Other calls into the same card would
block the exchange. The simulator models file and toolkit procedures.
Physical timing, PIN value checking, secure messaging, OTA processing and
execution of handset actions are outside its scope.

## Verification

Run the following from the module root. The race detector needs a supported
host toolchain with cgo enabled. The ordinary build and tests work without it.

```sh
unformatted=$(gofmt -l .)
test -z "$unformatted"
go build ./...
go test -count=1 ./...
go test -race -count=1 ./...
go vet ./...
GOOS=linux GOARCH=386 go vet ./...
~/go/bin/staticcheck ./...
~/go/bin/golangci-lint run ./...
go mod tidy -diff
CGO_ENABLED=0 go build ./...
CGO_ENABLED=0 go test -count=1 ./...
```

The same script discovers and runs every fuzz target locally and in CI.
The default is five seconds per target. CI uses two seconds for a smoke test.

```sh
bash scripts/fuzz.sh 5s
```

[deps_test.go](deps_test.go) checks the module directives, standard library
imports, package boundaries and cycles, including platform-specific files.
The tests use in-memory transports and fixed vectors and require no card,
serial port or network access.

## License

[MIT](LICENSE)
