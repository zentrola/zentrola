# PDFium WebAssembly module embedded by go-pdfium

`github.com/klippa-app/go-pdfium@v1.21.5` embeds `internal/pdfium_wasm/pdfium.wasm` into the Backend binary. The module is PDFium `chromium/8111` (commit `a50f1a595`), compiled to standalone WebAssembly with Emscripten 6.0.13 from the `wasm-standalone` branch of `jerbob92/pdfium-binaries`. go-pdfium's own `LICENSE` covers only the Go code, so the licenses of the code compiled into the module are kept here.

- `pdfium/`: `LICENSE` and `licenses/` from the `pdfium-wasm.tgz` asset of the `bblanchon/pdfium-binaries` release `chromium/8111`, built from the same PDFium revision. `LICENSE` is renamed to `LICENSE.pdfium-binaries`.
- `emscripten/`: Emscripten 6.0.13 `LICENSE`, plus the licenses of the runtime libraries it links into the module: musl (`system/lib/libc/musl/COPYRIGHT`), libc++, libc++abi and compiler-rt (`system/lib/*/LICENSE.TXT`).

When go-pdfium is upgraded, check the PDFium revision and Emscripten version of the new module, refresh these files, and rename this directory to the new module version. `scripts/Sync-ThirdPartyLicenses.ps1` fails if the directory for the current version is missing.
