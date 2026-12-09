# Third-Party Notices

Zentrola incorporates third-party software. The corresponding license texts are distributed in the `third_party_licenses` directory and remain the property of their respective copyright holders. Nothing in the Zentrola license changes the terms of those components.

The Go inventory is derived from the runtime dependency graph of `cmd/server` and `cmd/web`. The npm inventory contains production packages from `web/package-lock.json`. Run `scripts/Sync-ThirdPartyLicenses.ps1` after changing either dependency graph, then review and commit the result.

The Backend embeds a PDFium WebAssembly module through `github.com/klippa-app/go-pdfium` to extract text from PDF files. The module is PDFium `chromium/8111` compiled with Emscripten and includes third-party libraries such as FreeType, ICU, HarfBuzz, libjpeg-turbo, OpenJPEG, libpng, Little CMS, zlib, and Abseil, as well as Emscripten's runtime libraries (musl, libc++, libc++abi, compiler-rt). Their license texts are in the `pdfium` and `emscripten` subdirectories of `third_party_licenses/go/github.com_klippa-app_go-pdfium@<version>`. Portions of this software are copyright © The FreeType Project (www.freetype.org). All rights reserved. This software is based in part on the work of the Independent JPEG Group.

Machine-readable component and license metadata is produced by the repository's SBOM workflow for every release tag. This notice and the accompanying license texts must be included in standalone release bundles and container images.
