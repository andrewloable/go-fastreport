# Dependency report

Date: 2026-12-29. Mode: audit only (verdicts are proposals; nothing in the app was changed). Skill version: 0.4.0.
Platform scanned: windows/amd64 only. App license: MIT.

## Result

Third-party modules: 45 in the module graph, 21 of them used by the build or its tests -> unchanged (audit)
Third-party lines: 7,613,918 in the 21 used modules -> unchanged
Binary size (bytes, unchanged):

| Program | Size |
|---|---|
| examples/frx_json | 27,319,296 |
| examples/frx_to_html | 27,375,616 |
| examples/frx_to_pdf | 26,641,408 |
| examples/json_datasource | 27,317,760 |
| examples/report_from_structs | 27,725,824 |
| examples/simple_html_report | 27,330,048 |
| examples/xml_datasource | 27,320,320 |
| tools/compare_html | 3,771,904 |
| tools/compare_html_bytes | 2,992,640 |
| tools/compare_html_semantic | 3,614,720 |

Baseline: build, vet and all tests pass. Statement coverage across all packages: 84.7%.

If both removals recommended below are done, the used modules go from 21 to 5: expr, x/image, x/net, x/text and x/sys.

## Dependencies

All six direct dependencies are large libraries (more than 5,000 lines), so the developer decides each one.
"Reachable / total" is for the module itself. Reachable lines are an upper estimate where the library uses reflection.

| Module | Version | Reachable / total lines | License | Risk flags | Advisories | Proposed rung | Reason |
|---|---|---|---|---|---|---|---|
| github.com/xuri/excelize/v2 | v2.11.1 | 63,556 / 63,603 | BSD-3-Clause | net, reflect, unsafe | none | Developer decides; recommend **reimplement** | One file writes simple workbooks with it. Six more modules leave with it |
| github.com/expr-lang/expr | v1.17.8 | 15,865 / 31,242 | MIT | build_tags, generated, init, reflect | none | Developer decides; recommend **keep** | It is the expression engine of the port; a replacement is a new parser, type checker and evaluator |
| golang.org/x/image | v0.49.0 | 105,336 / 164,477 | BSD-3-Clause | asm, build_tags, init | none | Developer decides; recommend **keep** | Fonts, rasterizer, scaling, BMP and TIFF, used by 6 packages. Much of the size is embedded font data |
| golang.org/x/net | v0.65.0 | 7,922 / 92,192 | BSD-3-Clause | build_tags, generated | none | Developer decides; recommend **keep** | Its HTML tokenizer is the basis of the sanitizer in export/html/sanitize.go: a security-sensitive parser of outside input |
| golang.org/x/text | v0.45.0 | 264,305 / 540,732 | BSD-3-Clause | build_tags, generated, init, reflect | none | Developer decides; recommend **keep** | Collation reproduces the C# sort order; the standard library has none. x/image needs the module too |
| modernc.org/sqlite (tests only) | v1.46.1 | 301,517 / 4,217,886 | BSD-3-Clause | build_tags, generated, init, net, reflect, unsafe | none | Developer decides; recommend **reimplement** as a small fake `database/sql` driver | Four test files use it and nothing that ships does. Eight more modules leave with it |

### Modules that leave with a direct dependency

- **excelize** (7 modules with itself, 108,277 total lines, 69,109 reachable): richardlehane/mscfb and
  richardlehane/msoleps (Apache-2.0), tiendc/go-deepcopy (MIT), xuri/efp and xuri/nfp (BSD-3-Clause),
  golang.org/x/crypto (BSD-3-Clause; only md4 and ripemd160).
- **sqlite** (9 used modules with itself, 6,437,619 total lines, 85% of all third-party lines): dustin/go-humanize,
  mattn/go-isatty, ncruces/go-strftime (MIT), remyoudompheng/bigfft, golang.org/x/exp, modernc.org/mathutil
  (BSD-3-Clause), modernc.org/libc and modernc.org/memory (several license texts).
- **golang.org/x/sys** is shared: x/image needs its `cpu` package, the sqlite group its `windows` package. It stays while x/image stays.

The other 24 modules in the graph are not used by this build. None is a direct requirement, and `go mod tidy -diff`
reports nothing to remove, so there is no candidate for rung 1 (delete).

### What the app uses

- **excelize**, in export/xlsx/xlsx.go: create a workbook, name the sheet, set cell values and styles, add pictures, set
  column widths, write the file, and two cell-name helpers. A replacement can use `archive/zip` and `encoding/xml`,
  estimated at 500 to 800 lines of own code. The tests in export/xlsx read their output back with excelize, so they
  need their own small reader. Output should be opened once in Excel and LibreOffice by a person.
- **expr**, in expr/evaluator.go and expr/float_args.go: compile and run, custom functions, and two syntax-tree patches.
- **x/image**: export/image, export/html, export/pdf, barcode, gauge, utils.
- **x/net**: only the `html` package, in export/html/sanitize.go and two comparison tools.
- **x/text**: `collate` and `language` in data/datasource.go; `charmap.Windows1252` for one call at utils/rtf.go:438.
  That one call could be a 32-entry table, but the module would stay, so it gains nothing on its own.
- **sqlite**: data/connection_query_test.go and three test files in data/sql. A fake driver would no longer prove that
  the code works against a real SQL engine. An alternative that keeps that proof is to move these tests to a
  nested Go module, so that users of the library no longer have sqlite in their module graph.

### License gate

The license files of the direct dependencies and of the modules that ship were opened, and they agree with the scan.
Every module that ships is permissive (MIT, BSD-3-Clause, Apache-2.0) and fits an MIT app. The Apache-2.0 modules carry
no notice file. modernc.org/libc and modernc.org/memory contain several license texts and need a question before any
copying; they are used only by tests and copying them is not proposed.

## Scenario: every dependency removed and its code integrated

What it would mean to have no third-party modules at all, with the code the project needs copied into
`internal/thirdparty/`. This is an estimate: nothing was copied. Lines are the full source of the packages in the
windows/amd64 build, before pruning. For scale, the project's own code without tests is 103,271 lines.

| Variant | Modules copied | Packages | Lines copied | Source size | Modules left in go.mod |
|---|---|---|---|---|---|
| A. Copy everything, test dependencies too | 21 | 104 | 835,236 | 34.0 MB | 0 |
| B. Copy what ships; replace sqlite in the tests with a fake driver | 12 | 82 | 468,901 | 21.1 MB | 0 |
| C. As B, and replace excelize with own code (500 to 800 lines, estimated) | 5 | 55 | 239,224 | 15.2 MB | 0 |

**Variant C is the one to choose if the target is zero.** Of its 239,224 lines, 83,869 are font data and 94,110 are
Unicode and character-set tables. About 61,000 lines are left as code that a person would have to read:

| Module | Lines copied in C | What it needs |
|---|---|---|
| golang.org/x/image | 106,939 | Has assembly (package `vector`), a hard risk flag: ask first. Mostly font data |
| golang.org/x/text | 106,528 | Mostly generated tables. Collation tables cannot be pruned by function |
| github.com/expr-lang/expr | 16,387 | Uses reflection, so little can be pruned safely: 15,865 lines count as reachable |
| golang.org/x/net | 8,450 | Only the HTML parser. Security-sensitive: fixes would have to be ported by hand |
| golang.org/x/sys | 920 | Only the `cpu` package, needed by x/image. Has assembly: ask first |

**What improves**

- No later release of a dependency, malicious or not, can enter the build, and go.sum is no longer needed.
- Projects that use this library no longer get any third-party module through it.
- The build needs no module downloads.

**What gets worse**

- Security fixes no longer arrive by updating. Someone has to run the upstream fix check regularly and port each fix. This
  weighs most for the HTML parser behind the sanitizer, and for the image and font parsers, which read outside input.
- In variant C the repository's non-test code grows to a little over three times its present size.
- A project that also uses one of these libraries itself would have two copies in its program.
- Programs are not expected to become much smaller by copying alone, because the linker already drops unused code. Replacing
  excelize may save some. Neither was measured.

**Conditions**

- Licenses: everything in variants B and C is MIT, BSD-3-Clause or Apache-2.0 and may be copied into an MIT project. The
  license texts must be kept, and `THIRD_PARTY_NOTICES.md` is needed. Variant A also copies modernc.org/libc and
  modernc.org/memory, which have several license texts and need the developer's decision first.
- Other platforms need their own files, so the numbers for linux and macOS differ slightly.
- Every direct dependency is above the limit for copying without asking (1,500 lines), so each needs an explicit yes.
- All copied code has to pass the security check before it is accepted.

**Suggested order:** sqlite, excelize, x/net, expr, x/image (with x/sys), and x/text last, because x/image needs it.

**Assessment:** zero is possible, but not recommended. Removing sqlite and excelize brings most of the gain, from 21
used modules to 5. Copying the last five swaps automatic fixes for about 61,000 lines of code to maintain. Four of
those five are maintained by the Go team.

## Dependencies that remain

All of them. None has a recorded decision yet: there is no manifest, so all six direct dependencies are **undecided**.

## Security findings

No derived code exists, so no lines were read for the security check.
Advisories, looked up on 2026-12-29 with the developer's permission (OSV, and govulncheck v1.11.0 with tests included,
database of 2026-12-16):

- **Third-party modules: no known advisories** for any of the 45 modules.
- **Go standard library: 21 advisories in Go 1.27.0**, the toolchain on the machine that ran the audit. govulncheck
  reports 15 as reachable and 6 in imported packages without a call to the vulnerable code. All 21 are fixed in **Go 1.27.5**.

| Status | Advisories |
|---|---|
| Reachable, fixed in 1.27.2 | GO-2026-6603, 6605, 6607, 6608, 6610, 6611, 6612, 6613, 6617 |
| Reachable, fixed in 1.27.3 | GO-2026-6809 |
| Reachable, fixed in 1.27.4 | GO-2026-6859 |
| Reachable, fixed in 1.27.5 | GO-2026-7038, 7049, 7051, 7052 |
| Imported, not called | GO-2026-6599, 6600, 6604, 6609, 7037, 7039 |

**Resolved on 2026-12-29:** the machine was updated to Go 1.27.5 and the `go` line in go.mod was raised from 1.26.0 to 1.27.5. Build, vet
and all tests pass with it, and govulncheck reports no vulnerabilities.

Most are in net/http. Several example traces run only through test servers or through generic interface calls, so
"reachable" is an upper estimate. The clearest real paths are data/json/json.go:210 (decoding JSON, GO-2026-7038) and
data/json/json.go:265 (fetching a JSON data source over HTTP, GO-2026-6605, 7049 and 7051).

## Lock-down of the dependencies that stay

- go.sum is committed: pass
- `go mod verify`: pass
- Build with `-mod=readonly`: pass
- Checksum database is on: pass (it is skipped only for a private domain)
- Nothing in the project turns verification off: pass
- CI runs `govulncheck`: pass
- CI runs `go mod verify`: **finding**. Proposed fix: add the step to the test job in .github/workflows/ci.yml
- CI builds with `-mod=readonly`: **minor finding**. It is Go's default, but not written down. Proposed fix: `go build -mod=readonly ./...`
- CI runs the helper's `check`: **finding**. Proposed fix: add it once a manifest exists
- Updates are not merged automatically: pass (no update bot or auto-merge setting found in the repository)
- Also noticed: the GitHub Actions in ci.yml are pinned to movable tags. Pinning them to commit hashes closes the same
  kind of risk for the build pipeline.

## Tests added

None (audit). Call lines without coverage:

- export/image/fonts.go:211-212 and gauge/render.go:151: fallback to the built-in bitmap font when a font fails to load
- tools/compare_html/main.go (3 lines) and tools/compare_html_semantic/main.go (1 line): neither tool has tests for these calls

All call lines for excelize, expr and x/text are covered.

## Questions and answers

- Does the developer own this app? -> Not asked; taken from the license holder, the repository owner and the git user, which agree.
- May module names and versions be sent to `api.osv.dev` and `vuln.go.dev`? -> yes, 2026-12-29
- excelize: 1. keep, 2. reimplement (recommended), 3. skip -> open
- sqlite in tests: 1. keep, 2. fake driver (recommended), 3. skip, or move the tests to a nested module -> open
- expr, x/image, x/net, x/text: 1. keep and record the reason (recommended), 2. reimplement, 3. skip -> open
- Which platforms does the app ship for? -> open; only windows/amd64 was scanned
- May .github/workflows/ci.yml be edited for the findings above? -> open

## For review

Nothing is staged. The audit wrote only this report; afterwards, on request, the `go` line in go.mod was raised to 1.27.5, and README.md and GEMINI.md were updated to match.

## Limits

Protected against: later malicious or compromised releases, a hijacked maintainer account, new
transitive dependencies in an update. (This applies to dependencies once removed or copied; this audit removed none.)
Not protected against: code that was already malicious in the copied version.
Copied code receives no upstream fixes by itself; run the upstream fix check regularly.
This report is not legal advice.
