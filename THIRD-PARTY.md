# Work of others in Faraman

Faraman is under the GNU Affero General Public License, version 3 only: see `LICENSE`. It is made with the work below, whose licences ask to be shown. `faraman license` prints all of them, so that the program carries them wherever it goes.

## In the program

| What | From | Licence |
| --- | --- | --- |
| The standard library of Go | <https://go.dev> | BSD-3-Clause, and MIT for a small part, both below |
| `golang.org/x/crypto` | <https://pkg.go.dev/golang.org/x/crypto> | BSD-3-Clause, below |
| `golang.org/x/sys` | <https://pkg.go.dev/golang.org/x/sys> | BSD-3-Clause, below |
| `golang.org/x/term` | <https://pkg.go.dev/golang.org/x/term> | BSD-3-Clause, below |
| The list of time zones | <https://www.iana.org/time-zones> | Public domain |

The first four share one text:

```
Copyright 2009 The Go Authors.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are
met:

   * Redistributions of source code must retain the above copyright
notice, this list of conditions and the following disclaimer.
   * Redistributions in binary form must reproduce the above
copyright notice, this list of conditions and the following disclaimer
in the documentation and/or other materials provided with the
distribution.
   * Neither the name of Google LLC nor the names of its
contributors may be used to endorse or promote products derived from
this software without specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS
"AS IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT
LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR
A PARTICULAR PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT
OWNER OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL,
SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT
LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE,
DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY
THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT
(INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
```

A small part of this library, the copy of memory, comes from the system Inferno:

```
Copyright © 1994-1999 Lucent Technologies Inc. All rights reserved.
Revisions Copyright © 2000-2007 Vita Nuova Holdings Limited (www.vitanuova.com).  All rights reserved.
Portions Copyright 2009 The Go Authors. All rights reserved.

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in
all copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT.  IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN
THE SOFTWARE.
```

## In the container image only

| What | From | Licence |
| --- | --- | --- |
| The list of public certificate authorities | Mozilla, prepared by the package [`ca-certificates-bundle`](https://pkgs.alpinelinux.org/packages?name=ca-certificates-bundle) of Alpine Linux, not changed | [MPL-2.0](https://www.mozilla.org/MPL/2.0/) and MIT |

## Names

"WireGuard" is a registered trademark of Jason A. Donenfeld: see <https://www.wireguard.com/>. The names of the other services and systems belong to their owners too. None of them made, checked or approved Faraman.

## For the tests only

`e2e/package.json` names what the browser tests download. None of it is in what is published.
