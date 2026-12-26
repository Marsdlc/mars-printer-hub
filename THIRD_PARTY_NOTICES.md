# Third-party notices

## ha-bambulab data

The following files are based on data from [ha-bambulab](https://github.com/greghesp/ha-bambulab) and may have been trimmed or reformatted. The notice below applies to them.

- [server/internal/hms/hms_zh_cn.json](server/internal/hms/hms_zh_cn.json): Chinese HMS error messages.
- [frontend/public/filaments.json](frontend/public/filaments.json): Bambu filament IDs and properties.
- The two anonymized device payloads in [server/testdata/bambu/samples](server/testdata/bambu/samples/README.md), used as test fixtures.

MIT License

Copyright (c) 2023 ha-bambulab contributors

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.

## Trademarks

Bambu Lab and related product names are trademarks of their respective owners. This project is not affiliated with or endorsed by Bambu Lab.

The filament brand names, color names and logos in `frontend/public/color.json`, `frontend/public/spoolConfig.json` and `frontend/public/spool-logos/` belong to their respective owners. They are included only to identify the brands, and their use does not imply affiliation or endorsement.

## Runtime dependencies

The server binary and the Docker image bundle open-source libraries under their own licenses, listed in `server/go.mod` and `frontend/package-lock.json`. Unmodified copies of go-sql-driver/mysql (MPL 2.0) and Eclipse Paho (EPL 2.0 or EDL 1.0) are included; their source code is available from the module paths in `server/go.mod`. The Docker image is based on Alpine Linux and installs FFmpeg from its package repository.
