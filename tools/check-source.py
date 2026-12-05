#!/usr/bin/env python3
"""Check tracked source without printing possible credential values."""
import pathlib,re,subprocess,sys
root=pathlib.Path(__file__).resolve().parents[1]
files=subprocess.check_output(['git','ls-files','-z'],cwd=root).decode().split('\0')
patterns=[rb'-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----',rb'(?<![A-Za-z0-9])richme_[a-f0-9]{64}(?![a-f0-9])',rb'gh[pousr]_[A-Za-z0-9]{30,}',rb'AKIA[0-9A-Z]{16}']
patterns=[re.compile(x) for x in patterns];issues=[]
for name in filter(None,files):
    path=pathlib.Path(name)
    if any(x in path.parts for x in ['.production','.runtime','.rollback','.toolchain','data','node_modules','__pycache__']) or path.suffix in ['.sqlite3','.db','.Pix','.Px','.key','.pem','.p12']:
        issues.append((name,'private runtime file is tracked'));continue
    if any(p.search((root/path).read_bytes()) for p in patterns):issues.append((name,'possible credential in source'))
version=(root/'server-go/internal/buildinfo/VERSION').read_text().strip()
if not re.fullmatch(r'\d+\.\d+\.\d+(?:-[A-Za-z0-9.-]+)?',version):issues.append(('VERSION','invalid version'))
for name,reason in issues:print(name+': '+reason,file=sys.stderr)
if issues:raise SystemExit(1)
print('Source privacy checks passed; version '+version)
