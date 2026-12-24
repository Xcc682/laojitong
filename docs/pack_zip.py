# 重新生成交付 ZIP（排除 node_modules/dist/.tools/output 截图等本地产物）
# 用法：python -I -X utf8 docs/pack_zip.py
import argparse
import zipfile
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
parser = argparse.ArgumentParser()
parser.add_argument("--name", default="劳纪通-验收与源码-20261224.zip")
args = parser.parse_args()
if Path(args.name).name != args.name or not args.name.lower().endswith(".zip"):
    parser.error("--name 仅接受 ZIP 文件名")
OUT = ROOT / args.name
files = []
for f in ["README.md", "PRD.md", "PLAN.md", "RESEARCH.md", "SCOPE.md", "ACCEPTANCE.csv", "启动劳纪通.cmd"]:
    if (ROOT / f).exists():
        files.append(f)
for d in ["contracts", "deploy", "docs", "research", "qa", "交付材料"]:
    for p in sorted((ROOT / d).rglob("*")):
        if p.is_file():
            files.append(p.relative_to(ROOT).as_posix())
for p in sorted((ROOT / "server").rglob("*")):
    if p.is_file() and p.suffix in (".go", ".mod", ".sum", ".md"):
        files.append(p.relative_to(ROOT).as_posix())
for base in ["web", "mini"]:
    for p in sorted((ROOT / base).rglob("*")):
        if not p.is_file() or "node_modules" in p.parts or "dist" in p.parts or p.suffix in (".exe", ".log"):
            continue
        files.append(p.relative_to(ROOT).as_posix())
for p in sorted((ROOT / "output" / "acceptance").glob("*.log")):
    files.append(p.relative_to(ROOT).as_posix())

seen, final = set(), []
for f in files:
    path = Path(f)
    if any(part in {".tools", ".git", "node_modules", "__pycache__", "dist"} for part in path.parts):
        continue
    if (path.name.startswith((".env", "~$")) or path.name.endswith((".local.ps1", ".local.json"))
            or path.name == "project.private.config.json"
            or path.suffix.lower() in {".pem", ".crt", ".key", ".pfx", ".pyc", ".exe"}):
        continue
    if f.lower() not in seen:
        seen.add(f.lower())
        final.append(f)
with zipfile.ZipFile(OUT, "x", zipfile.ZIP_DEFLATED, compresslevel=7) as z:
    for f in final:
        z.write(ROOT / f, f)
print("saved", OUT.name, OUT.stat().st_size, "bytes;", len(final), "files")
