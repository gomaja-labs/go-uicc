# Standards and wire profiles

This is a map from public APIs to the fields they implement. The editions
and relationships below were checked on 2026-12-19. Clause numbers refer to
the linked editions. The scope is binary interchange and selected terminal
procedures. The project makes no claim of card, modem or terminal certification.

## Commands, files and transport

| Area | Source | Implemented behavior |
| --- | --- | --- |
| [APDU](../apdu) | [ISO/IEC 7816-4:2020][iso4] §§5.2, 5.4, 5.6 and [Amd 1:2023][iso4a] | Cases 1, 2S, 2E, 3S, 3E, 4S, 4E. Lc up to 65,535 and Le up to 65,536. CLA channel numbers 0–19. No secure messaging processing. |
| [BER-TLV](../bertlv) | [ISO/IEC 7816-4:2020][iso4] §§6.3–6.4, [TS 101 220 V19.1.0][101220] table 7.1 and [ITU-T X.690 (02/2021)][x690] §§8.1.2.2, 8.1.2.4 | One to four tag octets, one to five definite length octets. Indefinite length is an opt-in extension limited to constructed values. Size and element limits apply across the tree. |
| [Comprehension TLV](../ctlv) | [ETSI TS 101 220 V19.1.0][101220] §§7.1.1–7.1.2, tables 7.2 and 7.23 | CR is independent of the tag number. Short and three-octet tags, length prefixes `81`, `82` and `83`. Output uses the shortest tag and length forms. Tables 7.18–7.20 describe remote management templates. Table 7.23 assigns toolkit objects. |
| [AID and TAR](../aid) | [ISO/IEC 7816-5:2004][iso5], [TS 101 220 V19.1.0][101220] §§4, 6, tables D.1, E.1 and M.1, [GSMA SGP.02 v4.3][sgp] §2.2.3 and annex H | Five-octet RID and up to eleven PIX octets. USIM, ISIM, CSIM and EUICC values are prefixes. ISD-R and ECASD identify security domain instances. GPISD is a common Card Manager value. The three-octet TAR is scoped to the secure element. |
| [ATR](../card/atr.go) | [ISO/IEC 7816-3:2006][iso3] §8.2 and [Amd 1:2025][iso3a], [ETSI TS 102 221 V18.4.0][102221] §6.3.1 | Logical octets, TS, interface groups, protocols, historical bytes and conditional TCK. UICC service and capability bytes when present. |
| [Addressing](../fs) and [FCP](../fcp) | [ETSI TS 102 221 V18.4.0][102221] §§8.2–8.6, 9.2, 9.5.2, 11.1.1.3–4 | MF `3F00`, active ADF `7FFF`, DF_TELECOM `7F10`, DF_GSM `7F20`. Template `62` with descriptor, FID or name, sizes, lifecycle, SFI, PIN status and security attributes. |
| File commands | [ETSI TS 102 221 V18.4.0][102221] §§8.7, 10.1, 11.1.1–6, 11.1.17, 12.1.1 | SELECT by FID, path or application, STATUS, direct or SFI binary and record commands, MANAGE CHANNEL and GET RESPONSE. |
| [Status](../apdu/status.go) and [session](../card/session.go) | [ETSI TS 102 221 V18.4.0][102221] §§7.4.2.1, 10.2.1, 12.1.1 and [3GPP TS 51.011 V4.15.0][151011] §9.4 for legacy SIM statuses | Success `9000`, proactive command pending `91xx`, ongoing data transfer `92xx`, busy `9300`, continuations `61xx`, length correction `6Cxx`, warnings `62xx` and `63xx`, command and parameter failures `69xx` and `6Axx`. The session leaves legacy `9Exx` and `9Fxx` to the caller. |
| [Reserve](../card/reserve.go) and [T0](../card/t0.go) | [ETSI TS 102 221 V18.4.0][102221] §§7.3.1.1.0–5, 11.1.7.1, 12.1.1.1 and annex C.1.7 | A physical-card reservation prevents intervening commands across channels. Short case 4 omits Le. Case 2 and GET RESPONSE allow one data-free `6Cxx` correction. Cases 2 and 4 follow `61xx` with plain GET RESPONSE on the same channel. |
| [Proactive](../card/proactive.go) | [ETSI TS 102 221 V18.4.0][102221] §7.4.2.1 | Optionally report the FETCH length and restore `9000` for `91xx` after T=0 reassembly. FETCH and TERMINAL RESPONSE use the basic channel. |
| [AT modem](../transport/at) | [3GPP TS 27.007 V19.6.0][127007] §§8.17–18, 8.43, 8.45–46 and [TS 31.102 V19.6.0][131102] table 7.1.2-1 | CSIM and CGLA lengths count hexadecimal characters. CRSM status octets are decimal. CCHO returns a session ID owned by the modem. CCHC retires the handle. CGLA excludes GSM-context authentication. |

### Encoding and session details

* For a bare case 4 warning (`62xx`, `63xx`) or application status
  (`9xxx` except `9000`), T0 requests data with Le=`00` and preserves the
  original status. SEARCH RECORD `6282` skips this step. If the card rejects
  that first GET RESPONSE before returning data and without announcing a
  nonzero `6Cxx` length, the original status stands. After `61xx`, nonzero
  `6Cxx`, or partial data, a failed GET RESPONSE yields `card.ErrResponse`
  wrapping its `*apdu.StatusError`. Transport errors propagate. Local limits
  are 65,536 bytes and 256 empty continuations.
* Reservations cover callers sharing one session or modem. They cannot
  exclude baseband traffic. A type embedding a reserving transport and
  overriding `Transmit` must also override `Reserve` to retain that behavior.
* TS 101 220 table 7.1 refers BER tag coding to ISO/IEC 8825-1:2021
  (ITU-T X.690). Tag numbers 0–30 use one octet. Higher numbers use
  base-128 digits with a nonzero first digit. [Erratum 1][x690err]
  corrects the penultimate octet in figure 4. The codec caps the variable
  form at four octets to fit `bertlv.Tag`, a 32-bit value. This is an
  implementation limit. For example, `5F818101` is representable and
  `5F01` is non-minimal.
* TS 101 220 table D.1 note 4 assigns TAR `000001` to ISD-R, `000002`
  to ECASD and `00000D` through `00FFFF` inclusive to ISD-P. The note
  cites [GSMA SGP.22 v2.7][sgp22] and [SGP.32 v1.3][sgp32] as references
  [44] and [45]. SGP.32 §§2.4.2–4 use the security domains defined by
  SGP.22, identified as version 2.7 in SGP.32 reference [4].
* TS 102 221 tables 10.7 and 11.33 classify `92xx` as normal completion.
  SW2 carries TRANSACT DATA information. The legacy SIM profile in
  TS 51.011 §9.4.3 assigns `9240` to a memory problem. The status API
  applies the UICC profile. Under TS 102 221 table 10.9 the binary
  transfer helpers count `63Cx` as acknowledged after internal retries.
  It remains a warning in the general API because VERIFY PIN uses `x`
  for the remaining attempts after a failed verification.
* The simulator models one shared PIN under TS 102 221 §§9.4.1–4.
  Its verification survives channel changes and application selection.
  It does not model distinct local PINs in different directories.
* TS 102 221 §§8.7 and 11.1.17 define channel addressing and management.
  The session reserves each leased channel for its handle. A duplicate
  assignment invalidates that handle and triggers one best-effort close.
  The modem applies the same policy to opaque session IDs using TS 27.007
  §§8.45–46. These are local recovery policies.

FCP tag `8B` references access rules, `8C` carries compact conditions and
`AB` carries expanded objects. The codec checks their framing. It does not
evaluate arbitrary access policies. An omitted `88` allows the FID-derived
SFI where valid. An empty `88` disables short addressing. For a record file,
file size must equal record length times count. Linear fixed records allow
up to 255 bytes and cyclic records up to 254 (§§8.2.2.2–3).

## Elementary files

Each `Parse…` function consumes a whole transparent EF or a single linear
fixed record. The corresponding `Decode` function dispatches on the FID
within one application. All FIDs below are hexadecimal.

### Master file and DF_TELECOM

The [MF codecs](../ef/uicc) follow [ETSI TS 102 221 V18.4.0][102221].
[EF_RMA](../ef/telecom) is under MF/DF_TELECOM and follows
[ETSI TS 102 222 V17.1.0][102222].

| FID | EF | Structure | Clause and interpretation |
| --- | --- | --- | --- |
| `2F00` | DIR | Linear fixed | §13.1, application template, AID, label and additional objects |
| `2FE2` | ICCID | Transparent | §13.2, ten octets of low-nibble-first decimal digits with terminal `F` filler |
| `2F05` | PL | Transparent | §13.3, ordered two-byte language codes |
| `2F06` | ARR | Linear fixed | §§9.2.7, 13.4, access modes and security conditions |
| `6F53` | RMA | Linear fixed | TS 102 222 §7.2, BER length followed by proactive comprehension objects. There is no `D0` wrapper. Undefined padding is preserved. |

[ITU-T E.118 (09/2025)][e118] §6 specifies a 19-digit PAN, including the
telecommunications prefix `89` and the [ISO/IEC 7812-1:2017][iso7812]
annex B Luhn check digit. The ICCID codec enforces this profile.

### ADF_USIM

The [USIM codecs](../ef/usim) use [3GPP TS 31.102 V19.6.0][131102].
The last three entries are under DF_5GS (`5FC0`).

| FID | EF | Structure | Clause | Contents |
| --- | --- | --- | --- | --- |
| `6F07` | IMSI | Transparent | §4.2.2 | Length, identity type, odd/even indication and BCD digits |
| `6F60` | PLMNwAcT | Transparent | §4.2.5 | User-controlled five-byte selectors |
| `6F31` | HPPLMN | Transparent | §4.2.6 | Search period with ordinary and IoT scales |
| `6F38` | UST | Transparent | §4.2.8 | One-based service availability, including SMS-PP data download at 28 |
| `6F46` | SPN | Transparent | §4.2.12 | Display condition and sixteen-byte alpha field |
| `6F7B` | FPLMN | Transparent | §4.2.16 | Forbidden PLMNs, at least four three-byte slots |
| `6F7E` | LOCI | Transparent | §4.2.17 | TMSI, location area and update status |
| `6FAD` | AD | Transparent | §4.2.18 | Operation mode, additional information, MNC digit count and extensions |
| `6F73` | PSLOCI | Transparent | §4.2.23 | P-TMSI, signature, routing area and update status |
| `6F40` | MSISDN | Linear fixed | §4.2.26 | Alpha field, number, capability and extension references |
| `6F42` | SMSP | Linear fixed | §4.2.27 | Parameter indicators, addresses and message defaults |
| `6F56` | EST | Transparent | §4.2.47 | Enabled services in an independent bitmap |
| `6F57` | ACL | Transparent | §4.2.48 | Count and `DD` objects. Empty value indicates a network-provided APN. |
| `6F61` | OPLMNwAcT | Transparent | §4.2.53 | Operator-controlled five-byte selectors |
| `6F62` | HPLMNwAcT | Transparent | §4.2.54 | Home-network five-byte selectors |
| `6FC5` | PNN | Linear fixed | §4.2.58 | Full and short network names, additional objects |
| `6FC6` | OPL | Linear fixed | §4.2.59 | PLMN with wildcards, location range and PNN reference |
| `6FD9` | EHPLMN | Transparent | §4.2.84 | Equivalent home networks |
| `6FDB` | EHPLMNPI | Transparent | §4.2.85 | Presentation indication |
| `6FDC` | LRPLMNSI | Transparent | §4.2.86 | Last registered PLMN selection indication |
| `6FE3` | EPSLOCI | Transparent | §4.2.91 | EPS GUTI, last visited TAI and EPS update status |
| `6FE8` | NASCONFIG | Transparent | §4.2.94 | Ordered NAS parameters including T3245 behavior at `85` |
| `4F01` | 5GS3GPPLOCI | Transparent | §4.4.11.2 | 5G GUTI, tracking area and update status |
| `4F06` | UAC_AIC | Transparent | §4.4.11.7 | Four bytes of access identity configuration |
| `4F0E` | SOR-CMCI | Transparent | §4.4.11.15 | Optional `80` object with length-prefixed steering rules |

The two files at `4F06` and `4F0E` have distinct identifiers and layouts.
Using the former to write SOR-CMCI would target access identity configuration.
For SOR-CMCI, both a missing object and an empty object mean no rule.
The wire encoding preserves the difference.

The following companion specifications define the contents inside those files.

* [TS 24.008 V19.5.0][124008] §§10.5.1.3–4, 10.5.3.5a and 10.5.7.3
  define PLMN digits, identities, network names and GPRS timer units.
  MCC and MNC are strings, so `01` and `001` remain distinct. The NG-RAN
  access bit covers both NR and E-UTRA attached to a 5G core. TS 31.102
  tables 4.2.5.1–2 govern the effective E-UTRAN and GSM submodes.
* [TS 23.122 V19.7.0][123122] §4.4.3.3 and annex C cover the PLMN
  search period and steering. [TS 24.301 V19.8.0][124301] §9.9.3.12
  and [TS 24.501 V19.8.0][124501] §§9.11.3.4, 9.11.3.51 define EPS and
  5GS identities and the SOR-CMCI rule format. Rule order is significant.
  Semantic comparison skips spare criteria and surplus bytes, and treats a
  deactivated Tsor-cm as infinite.
* [TS 102 221 V18.4.0][102221] annex A and [TS 23.038 V19.0.0][123038]
  §§6.1.2.1, 6.2.1 define the GSM default alphabet, extensions, septet
  packing and UCS-2 alpha formats `80`, `81` and `82`. UCS-2 excludes
  surrogate code points. PNN uses the network-name coding and spare-bit
  count from TS 24.008.
* [TS 23.040 V19.0.0][123040] §§9.1.2.3, 9.1.2.5, [TS 24.011
  V19.0.0][124011] §8.2.5.2 and TS 31.102 §4.4.2.3 describe address
  lengths and dialling digits. TP lengths count useful semi-octets.
  RP and phone book lengths include the TON/NPI octet. MSISDN and SMSP
  resizing keeps their fixed fields at the end of the record.
* [TS 23.003 V19.8.0][123003] §9.1 specifies APN labels. The encoder
  retains case and omits the DNS root octet. [TS 24.368 V19.4.0][124368]
  §§5.3–7, 5.10e, 5.10zz–5.10zz2 and 5.10zz12–5.10zz14 define NAS
  parameters and retry ranges. `T3245` returns separate enabled and present
  flags. Absence defaults to disabled. Unknown parameters stay in wire order.

### ADF_ISIM

The [ISIM codecs](../ef/isim) follow [3GPP TS 31.103 V19.1.0][131103].

| FID | EF | Structure | Clause and interpretation |
| --- | --- | --- | --- |
| `6F02` | IMPI | Transparent | §4.2.2, private identity |
| `6F03` | DOMAIN | Transparent | §4.2.3, home network domain |
| `6F04` | IMPU | Linear fixed | §4.2.4, public identity |
| `6F07` | IST | Transparent | §4.2.7, one-based ISIM service table |
| `6F09` | P-CSCF | Linear fixed | §4.2.8, one-octet length, type and UTF-8 FQDN or binary IPv4/IPv6 address |

IMPI, DOMAIN and IMPU carry UTF-8 in tag `80`. The text profile rejects
empty values, malformed UTF-8 and control characters. It preserves the
stored text. Applications define identity, URI and routing policy.

## Card Application Toolkit

[ETSI TS 102 223 V19.0.0][102223] defines the common objects.
[3GPP TS 31.111 V19.4.0][131111] supplies the USIM-specific rules.
[ETSI TS 102 221 V18.4.0][102221] §§11.2.2–4 defines the basic-channel
APDU headers. [CAT](../cat) accepts encoded SMS TPDUs and bearer parameters.
It never sends a message or opens a network connection.

| Operation | Representation | Clauses |
| --- | --- | --- |
| ENVELOPE | `80 C2 00 00` with one BER object containing comprehension objects | TS 102 221 §11.2.2 |
| SMS-PP DOWNLOAD | `D1`, devices `83 → 81`, optional address `06`, TPDU `8B` | TS 31.111 §§7.1.1.2, 8.13, 9.1 |
| EVENT DOWNLOAD | `D6`, event list and device identities followed by event-specific objects | TS 102 223 §§7.5, 8.25 |
| TIMER EXPIRATION | `D7`, ID 1–8 and elapsed hours, minutes and seconds in swapped BCD | TS 102 223 §§7.4.2, 8.37–38 |
| FETCH | `80 12 00 00` with Le from `91xx`, including 256 for `9100` | TS 102 221 §§7.4.2.1, 11.2.3 |
| Proactive command | `D0`, command details, device identities, then ordered command objects | TS 102 223 §§6.5, 8.6–7, 9.2, 9.4 |
| REFRESH | Command `01`, modes `00` through `0A` | TS 102 223 §§6.6.13, 8.6, 8.18 and TS 31.111 §§6.6.13, 8.6, 8.90, 8.97, 8.146 |
| SEND SHORT MESSAGE and PROVIDE LOCAL INFORMATION | Commands `13` and `26` | TS 31.111 §§6.6.9, 6.6.15, 8.6 |
| OPEN CHANNEL, CLOSE CHANNEL, RECEIVE DATA, SEND DATA and GET CHANNEL STATUS | Commands `40` through `44`, channel devices `21` through `27` | TS 102 223 §§6.6.27–31, 8.6, 8.52–59 |
| TERMINAL RESPONSE | `80 14 00 00`, unwrapped command details, terminal-to-UICC devices, result and conditional cause | TS 102 221 §11.2.4, TS 102 223 §§6.8, 8.12 and TS 31.111 §8.12 |

TS 102 223 annex C, table C.1 restricts the BER value length to 0–255.
The first length byte is `00`–`7F` or `81` followed by `80`–`FF`.
For a command APDU, TS 102 221 §10.1.4 caps the complete data field at
255 bytes. ENVELOPE includes the BER header in this count. TERMINAL
RESPONSE carries unwrapped comprehension objects. FETCH has a 256-byte
response limit under §10.1.6.

REFRESH modes `01`, `02` and `06` require a File List (tag `12`) with
a count and full paths starting at MF. Mode `07` requires an ordered
PLMNwAcT List (tag `72`) and allows SOR-CMCI. Mode `08` uses a PLMN List
for I-WLAN. Mode `0A` requires an AID and prohibits a File List.

The [simulator](../sim) models a single outstanding FETCH. It validates
the command details echoed in a terminal response, including the CR bit.
If the terminal cannot recover the command number, TS 102 223 §6.8.1
associates the permitted all-zero error details with the last FETCH.
Other command types and optional data may be inspected as generic objects.
A successful parse does not imply support for every terminal feature.

## Capture checks

The [identity](../ef/usim/identity_test.go), [network selector](../ef/usim/plmn_test.go)
and [location](../ef/usim/location_test.go) tests replay eight fixed,
non-secret captures. All eight re-encode byte for byte. They do not require
a connected device.

| Source | EF | Checked result |
| --- | --- | --- |
| C2T | SPN | Display `01`. The raw name is `GSMA\x11TEST`. Byte `11` is an underscore in the GSM alphabet, giving `GSMA_TEST`. |
| C2T | FPLMN | `208-15` followed by three unused slots |
| C2T | UST | All 128 service bits, including service 28 set |
| C2T | AD | Type approval `80` and two MNC digits |
| Mudi 7 | SPN | Display `00` and `comium` |
| Mudi 7 | HPPLMN | `05` gives 30 minutes on the ordinary scale |
| Mudi 7 | AD | Normal mode and two MNC digits |
| Mudi 7 | EPSLOCI | Last visited PLMN `208-01`, TAC `FFFE` and status `01` |

In EF_EPSLOCI, TS 31.102 §4.2.91 assigns `000` in bits b3–b1 to
**updated**, `001` to **not updated** and `010` to **roaming not allowed**.
The Mudi byte is preserved and decoded as **not updated**.

## Internet specifications and corrections

The RFC Editor publication records, Datatracker document histories, filtered
update and obsolescence relationships, and full errata records were compared
on 2026-12-19. The two sets of published relationships agreed. The relevant
working group listings for [RADEXT][radext], [SIPCORE][sipcore],
[DNSOP][dnsop], [DNSSD][dnssd] and [TCPM][tcpm] showed no pending replacement
that changes these stored fields.

* The CLI emits UTF-8 JSON under [RFC 8259][r8259] §§3–8.1. Ordered
  arrays preserve duplicate TLV tags. Binary values are uppercase hex
  strings, a local display convention. Verified erratum 5318 requires
  escaping the solidus in strings. Verified errata 5210, 7383, 7600 and
  7603 clarify the STD number, literal grammar, number syntax and string
  terminology. They leave the hexadecimal display convention unchanged.
* [RFC 3629][r3629] §§3–4 is the UTF-8 reference. It has no recorded
  updates or errata. The [ISIM text codec](../ef/isim/isim.go) checks the
  octet sequences using Go's UTF-8 validator.
* APNs follow the 3GPP subset of [RFC 1035][r1035] §§2.3.1, 2.3.4 and
  [RFC 1123][r1123] §2.1, including verified errata 558 and 1354.
  Labels allow an initial digit, are limited to 63 octets and have no
  leading or trailing hyphen. [RFC 2181][r2181] §11 distinguishes arbitrary
  DNS labels from application restrictions. [RFC 4343][r4343] §§2–4
  clarifies case handling. Its verified erratum 2647 concerns escaping in
  presentation format. APN input has no such escapes.
* [RFC 7542][r7542] is the current NAI reference for IMPI consumers.
  Verified errata 5462 and 8105 address realm routing and an invalid
  escaped example. These affect identity policy, outside EF text encoding.
  No SIP parser or registration procedure from [RFC 3261][r3261] is run.
* BIP uses transport identifiers from TS 102 223 §8.59. The selectors
  describe UDP and TCP. Transport behavior under [RFC 768][r768] and
  [RFC 9293][r9293] is outside this module.

<details>
<summary>Errata reviewed without applying held or rejected proposals</summary>

The counts refer to published updates, including those outside the field
profile. The links open the errata records. Held and rejected numbers are
listed for review only. RFC 1123 also has reported erratum 9207 concerning
a file-transfer example outside this profile.

| Document | Updates | Held for Document Update | Rejected |
| --- | ---: | --- | --- |
| [RFC 8259][e8259] | 0 | 7650, 8438, 9095 | 5218, 5853, 6208, 7307, 7617, 7673, 8622, 8874 |
| [RFC 3629][e3629] | 0 | — | — |
| [RFC 7542][e7542] | 0 | — | — |
| [RFC 1035][e1035] | 29 | 1813, 2646, 2691, 3230, 3421, 3691, 4227, 5463, 5626, 5915, 5974, 5975, 6260, 6261, 6262, 8101 | 4226 |
| [RFC 1123][e1123] | 6 | — | 1081, 1353, 2464, 6134, 8727 |
| [RFC 2181][e2181] | 7 | — | 6446 |
| [RFC 4343][e4343] | 1 | 5112, 6361, 7290 | 119 |
| [RFC 3261][e3261] | 21 | 678, 832, 1471, 1472, 1682, 2769, 3098, 3102, 3237, 3684, 3875, 4385, 4675, 5598, 5653, 6793 | 1742, 2910, 4275, 4379, 4553, 5619 |
| [RFC 768][e768] | 1 | — | — |
| [RFC 9293][e9293] | 0 | 8804, 8805 | 8654, 8760, 8916 |
| Superseded NAI specification | 0 | 816 | 753, 1623, 1848, 1849, 1850 |
| Superseded TCP specification | 4 | 1561, 1565, 1569, 1571, 2296, 2297, 2298, 2748, 2749, 2934, 3213, 3300, 3301, 3305, 4314, 4566, 4580, 4785, 6222, 6281, 6282, 6305, 6476, 6477 | 784, 1496, 1563, 1566, 1567, 1568, 1570, 2771, 3602, 3972, 4753, 7051 |

</details>

## Source editions

The ISO links identify the published editions and amendments. Draft revisions
are excluded. The profile uses published ETSI and 3GPP tables for the UICC
fields. Source documents are linked here and are unnecessary at build time.

<details>
<summary>PDF checksums from 2026-12-19</summary>

| Source | Bytes | SHA-256 |
| --- | ---: | --- |
| [ETSI TS 101 220][101220] | 278166 | `003a2154a4c097c5e37acb31c0ad6acc850303a8ed583069916734a2ca260196` |
| [ETSI TS 102 221][102221] | 1347349 | `2d55dafa045513842797dd789544e152ca09e13cdeac1ca4c1011890b228c9f3` |
| [ETSI TS 102 222][102222] | 190308 | `7fc5047fd4ceac6d3996822512f19e1a2da277aa761daaabd19ec2edd9aeb961` |
| [ETSI TS 102 223][102223] | 1652943 | `77910a6412fc4e9b51c13ecf61109138aab6c9db33c33da49f54c4128ab3e97c` |
| [ETSI TS 123 003][123003] | 1158507 | `0e136c8a3d8b80d58709fc1e9b4884609b26b8d5af846003303b7bea407b5887` |
| [ETSI TS 123 038][123038] | 319809 | `68c74cd0ef9233e4347e73104f1626ea9a1528b458afc4b129090bf8b4c40bc6` |
| [ETSI TS 123 040][123040] | 1360001 | `5c467e4bfe8dbaf020f384cd407a208b3d38d96d640ef5cf6a8a100f29791eeb` |
| [ETSI TS 123 122][123122] | 1355946 | `e88a0ec3019268c284ecd936e4c0a61a1f2e4c5c727c92599eda96fad2a28f4a` |
| [ETSI TS 124 008][124008] | 4935473 | `2bb9cc2a0292561771223812b39ed3a2b88adfa0e60de52acab7d9ae8cb1060e` |
| [ETSI TS 124 011][124011] | 1693485 | `0804f546fccb5bddaecc7cd53a9f66e19fc8763ecb861e89a3da7faaf5ca4701` |
| [ETSI TS 124 301][124301] | 4568681 | `48ea2139ae536d27efba914a16f0b6567821a815e5158deabc3cf7beb9ac45cb` |
| [ETSI TS 124 368][124368] | 339966 | `1ad38c0e607571b51e21db23c4654f13e8430bc58033dd8340a2a6456fb96ffc` |
| [ETSI TS 124 501][124501] | 7600336 | `2532c0201bbaef1375a00c3aa1d7621d27ce2e74fdfe9abd1bcc06116fb4c085` |
| [ETSI TS 127 007][127007] | 2614127 | `2dc01a05630952c147b6e4bf11ff6088f67499c98d0073a7c48bf70a633adc9f` |
| [ETSI TS 131 101][131101] | 195855 | `59ebedaeb4709c29cf73d8c97adb6f1babeb396412b4faffbcf30b5ffd1b7e03` |
| [ETSI TS 131 102][131102] | 2391450 | `804f303fc09cc50e4902dd5442e652c17179ae2b9697f767cb5ac0e3b38763e8` |
| [ETSI TS 131 103][131103] | 362096 | `fcaf35934531a37658f17a7d3905368265a8150ef1b0ca4d0999fc0753950356` |
| [ETSI TS 131 111][131111] | 1043665 | `cc757e947d7d8be7455bb8c6bc7d4a3e67d5b3a161c2f30c3660a0785ad323ca` |
| [ETSI TS 131 130][131130] | 181187 | `d94154dcef81fe6562210da229449b1be4c1c8e36f84fd2e5e363b54864e4947` |
| [ETSI TS 151 011][151011] | 931360 | `41d0d9d6213b539b7ca29b4df5ea328d1c9348f80c54da4f24b2d9ba2f5e23a0` |
| [ITU-T E.118 (09/2025)][pan] | 529216 | `df0b591e5e697b96119704f3eb47ce00a706e8efe4eabd5d06cfa4a31b2bba3a` |
| [GSMA SGP.02 v4.3][sgp] | 6789356 | `cf232d1993ea83e3e99939f95ba9c163cd1c3cedfe463030e93ce662cb92a777` |
| [GSMA SGP.32 v1.3][sgp32] | 3037478 | `22da48344c9843efde597741a31892455fcb1c51e2f18cce98215e41268e927b` |

</details>

[x690]: https://www.itu.int/rec/T-REC-X.690/en
[x690err]: https://www.itu.int/rec/T-REC-X.690-202109-I!Err1/en
[sgp22]: https://www.gsma.com/solutions-and-impact/technologies/esim/gsma_resources/sgp-22-v2-7/
[sgp32]: https://www.gsma.com/solutions-and-impact/technologies/esim/wp-content/uploads/2026/05/SGP.32-v1.3.pdf
[iso4]: https://www.iso.org/standard/77180.html?browse=tc
[iso4a]: https://www.iso.org/standard/84943.html
[iso3]: https://www.iso.org/standard/38770.html
[iso3a]: https://www.iso.org/standard/84545.html
[iso5]: https://www.iso.org/standard/34259.html
[iso7812]: https://www.iso.org/standard/70484.html
[e118]: https://www.itu.int/rec/T-REC-E.118-202509-I
[radext]: https://datatracker.ietf.org/wg/radext/documents/
[sipcore]: https://datatracker.ietf.org/wg/sipcore/documents/
[dnsop]: https://datatracker.ietf.org/wg/dnsop/documents/
[dnssd]: https://datatracker.ietf.org/wg/dnssd/documents/
[tcpm]: https://datatracker.ietf.org/wg/tcpm/documents/
[r8259]: https://datatracker.ietf.org/doc/rfc8259/
[e8259]: https://errata.rfc-editor.org/search/?rfc_number=8259&presentation=records
[r3629]: https://datatracker.ietf.org/doc/rfc3629/
[e3629]: https://errata.rfc-editor.org/search/?rfc_number=3629&presentation=records
[r7542]: https://datatracker.ietf.org/doc/rfc7542/
[e7542]: https://errata.rfc-editor.org/search/?rfc_number=7542&presentation=records
[r1035]: https://datatracker.ietf.org/doc/rfc1035/
[e1035]: https://errata.rfc-editor.org/search/?rfc_number=1035&presentation=records
[r1123]: https://datatracker.ietf.org/doc/rfc1123/
[e1123]: https://errata.rfc-editor.org/search/?rfc_number=1123&presentation=records
[r2181]: https://datatracker.ietf.org/doc/rfc2181/
[e2181]: https://errata.rfc-editor.org/search/?rfc_number=2181&presentation=records
[r4343]: https://datatracker.ietf.org/doc/rfc4343/
[e4343]: https://errata.rfc-editor.org/search/?rfc_number=4343&presentation=records
[r3261]: https://datatracker.ietf.org/doc/rfc3261/
[e3261]: https://errata.rfc-editor.org/search/?rfc_number=3261&presentation=records
[r768]: https://datatracker.ietf.org/doc/rfc768/
[e768]: https://errata.rfc-editor.org/search/?rfc_number=768&presentation=records
[r9293]: https://datatracker.ietf.org/doc/rfc9293/
[e9293]: https://errata.rfc-editor.org/search/?rfc_number=9293&presentation=records
[101220]: https://www.etsi.org/deliver/etsi_ts/101200_101299/101220/19.01.00_60/ts_101220v190100p.pdf
[102221]: https://www.etsi.org/deliver/etsi_ts/102200_102299/102221/18.04.00_60/ts_102221v180400p.pdf
[102222]: https://www.etsi.org/deliver/etsi_ts/102200_102299/102222/17.01.00_60/ts_102222v170100p.pdf
[102223]: https://www.etsi.org/deliver/etsi_ts/102200_102299/102223/19.00.00_60/ts_102223v190000p.pdf
[123003]: https://www.etsi.org/deliver/etsi_ts/123000_123099/123003/19.08.00_60/ts_123003v190800p.pdf
[123038]: https://www.etsi.org/deliver/etsi_ts/123000_123099/123038/19.00.00_60/ts_123038v190000p.pdf
[123040]: https://www.etsi.org/deliver/etsi_ts/123000_123099/123040/19.00.00_60/ts_123040v190000p.pdf
[123122]: https://www.etsi.org/deliver/etsi_ts/123100_123199/123122/19.07.00_60/ts_123122v190700p.pdf
[124008]: https://www.etsi.org/deliver/etsi_ts/124000_124099/124008/19.05.00_60/ts_124008v190500p.pdf
[124011]: https://www.etsi.org/deliver/etsi_ts/124000_124099/124011/19.00.00_60/ts_124011v190000p.pdf
[124301]: https://www.etsi.org/deliver/etsi_ts/124300_124399/124301/19.08.00_60/ts_124301v190800p.pdf
[124368]: https://www.etsi.org/deliver/etsi_ts/124300_124399/124368/19.04.00_60/ts_124368v190400p.pdf
[124501]: https://www.etsi.org/deliver/etsi_ts/124500_124599/124501/19.08.00_60/ts_124501v190800p.pdf
[127007]: https://www.etsi.org/deliver/etsi_ts/127000_127099/127007/19.06.00_60/ts_127007v190600p.pdf
[131101]: https://www.etsi.org/deliver/etsi_ts/131100_131199/131101/19.00.00_60/ts_131101v190000p.pdf
[131102]: https://www.etsi.org/deliver/etsi_ts/131100_131199/131102/19.06.00_60/ts_131102v190600p.pdf
[131103]: https://www.etsi.org/deliver/etsi_ts/131100_131199/131103/19.01.00_60/ts_131103v190100p.pdf
[131111]: https://www.etsi.org/deliver/etsi_ts/131100_131199/131111/19.04.00_60/ts_131111v190400p.pdf
[131130]: https://www.etsi.org/deliver/etsi_ts/131100_131199/131130/19.02.00_60/ts_131130v190200p.pdf
[151011]: https://www.etsi.org/deliver/etsi_ts/151000_151099/151011/04.15.00_60/ts_151011v041500p.pdf
[pan]: https://www.itu.int/rec/dologin_pub.asp?lang=e&id=T-REC-E.118-202509-I!!PDF-E&type=items
[sgp]: https://www.gsma.com/solutions-and-impact/technologies/esim/wp-content/uploads/2023/02/SGP.02-v4.3.pdf
