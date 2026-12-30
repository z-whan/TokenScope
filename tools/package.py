"""Bundle two cross-compiled Mach-O executables without changing either slice."""
from __future__ import annotations

import hashlib
import os
from pathlib import Path
import plistlib
import struct
import subprocess
import zipfile

ROOT = Path(__file__).resolve().parents[1]
OUT = ROOT / "dist"
WORK = ROOT / ".work"
NAME = "TokenScope"
ARCHES = (("amd64", 0x01000007), ("arm64", 0x0100000C))
MAC_EXE = f"{NAME}.app/Contents/MacOS/{NAME}"


def macho(raw: bytes, cpu: int) -> tuple[int, int]:
    magic, arch, subtype, filetype, count, size, _, _ = struct.unpack_from("<8I", raw)
    assert magic == 0xFEEDFACF and arch == cpu and filetype == 2
    offset = 32
    minimum = 0
    for _ in range(count):
        kind, n = struct.unpack_from("<II", raw, offset)
        assert n >= 8 and offset + n <= len(raw)
        if kind == 0x32:
            platform, minimum = struct.unpack_from("<II", raw, offset + 8)
            assert platform == 1
        if kind == 0x24:
            minimum = struct.unpack_from("<I", raw, offset + 8)[0]
        offset += n
    assert offset == 32 + size and 0 < minimum <= 0x0D0000, "Check macOS deployment target"
    return arch, subtype


def universal() -> bytes:
    out = bytearray(struct.pack(">II", 0xCAFEBABE, len(ARCHES)) + bytes(20 * len(ARCHES)))
    for index, (name, cpu) in enumerate(ARCHES):
        data = (WORK / ("mac-" + name)).read_bytes()
        arch, subtype = macho(data, cpu)
        align = 14
        out.extend(bytes((-len(out)) % (1 << align)))
        struct.pack_into(">5I", out, 8 + 20 * index, arch, subtype, len(out), len(data), align)
        out.extend(data)
    return bytes(out)


def check_mac(raw: bytes):
    assert struct.unpack_from(">II", raw) == (0xCAFEBABE, 2)
    last = 48
    for i, (name, cpu) in enumerate(ARCHES):
        arch, subtype, off, size, align = struct.unpack_from(">5I", raw, 8 + 20 * i)
        assert arch == cpu and off >= last and off % (1 << align) == 0
        segment = raw[off:off+size]
        assert macho(segment, cpu) == (arch, subtype)
        assert segment == (WORK / ("mac-" + name)).read_bytes()
        last = off + size
    assert last == len(raw)


def check_windows(raw: bytes):
    assert raw[:2] == b"MZ"
    pe = struct.unpack_from("<I", raw, 60)[0]
    assert raw[pe:pe+4] == b"PE\0\0"
    assert struct.unpack_from("<H", raw, pe + 4)[0] == 0x8664
    assert struct.unpack_from("<H", raw, pe + 24 + 68)[0] == 2, "expected Windows GUI executable"


def plist() -> bytes:
    return plistlib.dumps({
        "CFBundleExecutable": NAME,
        "CFBundleIdentifier": "local.tokenscope.desktop",
        "CFBundleName": NAME,
        "CFBundleDisplayName": NAME,
        "CFBundleIconFile": NAME + ".icns",
        "CFBundleDevelopmentRegion": "zh-Hans",
        "CFBundleInfoDictionaryVersion": "6.0",
        "CFBundleShortVersionString": "1.0",
        "CFBundleVersion": "1",
        "CFBundlePackageType": "APPL",
        "LSMinimumSystemVersion": "13.0",
        "NSHighResolutionCapable": True,
        "LSUIElement": True,
        "NSAppTransportSecurity": {"NSAllowsLocalNetworking": True},
        "NSLocalNetworkUsageDescription": "只在你开启同步后，经 Tailscale 与配对电脑交换匿名用量统计。",
    })


def licenses() -> bytes:
    def go(*args: str) -> str:
        return subprocess.check_output(["go", *args], cwd=ROOT, text=True, encoding="utf-8").strip()
    sources = [("Go runtime and standard library", Path(go("env", "GOROOT")) / "LICENSE")]
    for line in go("list", "-m", "-f", "{{.Path}}|{{.Version}}|{{.Dir}}", "all").splitlines():
        module, version, directory = line.split("|", 2)
        if module == "tokenscope":
            continue
        d = Path(directory)
        sources.append((module + " " + version, next(d.glob("LICENSE*"))))
        if module == "github.com/jchv/go-webview2":
            sources.append(("Microsoft WebView2 SDK", d / "webviewloader" / "sdk" / "LICENSE.txt"))
    text = "\n\n".join(f"{label}\n{'=' * 76}\n{file.read_text(encoding='utf-8-sig')}" for label, file in sources)
    return text.encode("utf-8")


def pack(name: str, files: dict[str, bytes]):
    target = OUT / name
    temp = target.with_suffix(".tmp")
    with zipfile.ZipFile(temp, "w", compression=zipfile.ZIP_DEFLATED, compresslevel=9) as z:
        for filename, data in files.items():
            entry = zipfile.ZipInfo(filename)
            entry.create_system = 3
            entry.external_attr = (0o100755 if filename == MAC_EXE or filename.endswith(".exe") else 0o100644) << 16
            z.writestr(entry, data, zipfile.ZIP_DEFLATED, compresslevel=9)
    with zipfile.ZipFile(temp) as z:
        assert z.testzip() is None and z.namelist() == list(files)
        if MAC_EXE in files:
            check_mac(z.read(MAC_EXE))
            assert z.getinfo(MAC_EXE).external_attr >> 16 & 0o111
            assert plistlib.loads(z.read(f"{NAME}.app/Contents/Info.plist"))["CFBundleExecutable"] == NAME
        if "TokenScope.exe" in files:
            check_windows(z.read("TokenScope.exe"))
    os.replace(temp, target)
    return target


def main():
    OUT.mkdir(exist_ok=True)
    win = ROOT / "TokenScope.exe"
    mac = universal()
    check_mac(mac)
    readme = (ROOT / "使用说明.md").read_bytes()
    notices = licenses()
    (ROOT / "THIRD_PARTY_NOTICES.txt").write_bytes(notices)
    common = {"使用说明.md": readme, "THIRD_PARTY_NOTICES.txt": notices}
    packages = [
        win,
        pack("TokenScope-Windows-x64.zip", {win.name: win.read_bytes(), **common}),
        pack("TokenScope-macOS-Universal.zip", {
            MAC_EXE: mac,
            f"{NAME}.app/Contents/Info.plist": plist(),
            f"{NAME}.app/Contents/Resources/{NAME}.icns": (ROOT / "winres" / (NAME + ".icns")).read_bytes(),
            **common,
        }),
    ]
    hashes = []
    for f in packages:
        digest = hashlib.sha256(f.read_bytes()).hexdigest()
        hashes.append(f"{digest}  {f.name}")
        print(f"{f.name}  {f.stat().st_size / 1048576:.2f} MiB  {digest}")
    (OUT / "SHA256SUMS.txt").write_text("\n".join(hashes) + "\n", encoding="utf-8")


if __name__ == "__main__":
    main()
