"""Compare the public extension download with the current CI build."""
import hashlib
import json
from pathlib import Path
from zipfile import ZipFile

root = Path(__file__).resolve().parents[2]
dist = root / "apps/extension/dist"
downloads = root / "apps/web/public/downloads"
archive = downloads / "seller-ops-extension.zip"
meta = json.loads(archive.with_suffix(".json").read_bytes())
version = json.loads((dist / "manifest.json").read_bytes())["version"]


def require(condition, message):
    if not condition:
        raise SystemExit(f"{message}. Run npm run ext:pack and commit both download files.")


require(meta["version"] == version, "Download version differs from extension manifest")
require(meta["fileName"] == archive.name, "Wrong download filename")
require(meta["downloadUrl"] == f"/api/ecom/extension/{archive.name}", "Wrong download URL")
require(meta["sizeBytes"] == archive.stat().st_size, "Download size mismatch")
require(meta["sha256"] == hashlib.sha256(archive.read_bytes()).hexdigest(), "ZIP checksum mismatch")

# ZIP timestamps and compression may vary. Compare every unpacked file instead.
files = {p.relative_to(dist).as_posix(): p for p in dist.rglob("*") if p.is_file()}
with ZipFile(archive) as package:
    require(sorted(package.namelist()) == sorted(files), "ZIP file list differs from build")
    for name, path in files.items():
        require(package.read(name) == path.read_bytes(), f"Stale extension file {name}")
print(f"Verified extension download v{version} ({len(files)} files)")
