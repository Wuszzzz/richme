"""Read-only portable export. Only run locally where Pixiu is installed.

The JSON contains private data; stream it directly to a local importer or save
with --output (0600). No application key or binary is included in the snapshot.
"""
import argparse,base64,ctypes as C,hashlib,json,os,struct,sys
from pathlib import Path
bridge_dir=os.environ.get('RICHME_PIXIU_BRIDGE_DIR')
if bridge_dir: sys.path.insert(0,str(Path(bridge_dir).expanduser().resolve()))
try:
    from pixiu_api.database import Database,list_books,DatabaseError
except ImportError:
    raise SystemExit('可选迁移工具需要自行提供兼容的本机只读桥接，并设置 RICHME_PIXIU_BRIDGE_DIR。RICHME 服务运行不依赖此工具。')

def quote(v):return '"'+v.replace('"','""')+'"'
def raw_rows(db,table):
    stmt=C.c_void_p()
    lib=db.lib
    lib.sqlite3_column_blob.argtypes=[C.c_void_p,C.c_int];lib.sqlite3_column_blob.restype=C.c_void_p
    if lib.sqlite3_prepare_v2(db.db,('SELECT * FROM '+quote(table)).encode(),-1,C.byref(stmt),None):raise DatabaseError('无法读取来源表 '+table)
    try:
        if not lib.sqlite3_stmt_readonly(stmt):raise DatabaseError('拒绝非只读导出')
        n=lib.sqlite3_column_count(stmt)
        columns=[lib.sqlite3_column_name(stmt,i).decode() for i in range(n)]
        rows=[];hashes=[]
        while True:
            rc=lib.sqlite3_step(stmt)
            if rc==101:break
            if rc!=100:raise DatabaseError('读取来源表失败 '+table)
            row=[];h=hashlib.sha256()
            for i in range(n):
                typ=lib.sqlite3_column_type(stmt,i)
                if typ==5:value=None;tag=b'N';raw=b''
                elif typ==1:value=lib.sqlite3_column_int64(stmt,i);tag=b'I';raw=str(value).encode()
                elif typ==2:value=lib.sqlite3_column_double(stmt,i);tag=b'R';raw=struct.pack('>d',value)
                elif typ==4:
                    size=lib.sqlite3_column_bytes(stmt,i);ptr=lib.sqlite3_column_blob(stmt,i);raw=C.string_at(ptr,size) if ptr else b'';tag=b'B';value={'$blob':base64.b64encode(raw).decode()}
                else:
                    ptr=lib.sqlite3_column_text(stmt,i);size=lib.sqlite3_column_bytes(stmt,i);raw=C.string_at(ptr,size) if ptr else b'';tag=b'T'
                    try:value=raw.decode('utf-8')
                    except UnicodeDecodeError:value={'$text':base64.b64encode(raw).decode()}
                row.append(value);h.update(tag);h.update(struct.pack('>Q',len(raw)));h.update(raw)
            rows.append(row);hashes.append(h.hexdigest())
        digest=hashlib.sha256(''.join(x+'\n' for x in sorted(hashes)).encode()).hexdigest()
        return {'name':table,'columns':columns,'rows':rows,'sha256':digest}
    finally:lib.sqlite3_finalize(stmt)
def snapshot(book_id):
    with Database(book_id) as db:
        db.query('BEGIN')
        tables=db.query("SELECT name,sql FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name",limit=1000)
        h=hashlib.sha256()
        for t in tables:h.update(t['sql'].encode());h.update(b'\0')
        result={'format':'pixiu-portable-v1','version':'8.11.0','schema_sha256':h.hexdigest(),'tables':[raw_rows(db,t['name']) for t in tables], 'checks':[]}
        for view in ('AccountBalance','ReportDailyDetail','ReportSofpDetail','TransWithOpenFund'):
            check=raw_rows(db,view)
            result['checks'].append({'name':view,'columns':check['columns'],'sha256':check['sha256'],'rows':len(check['rows'])})
        db.query('COMMIT')
        return result
def main():
    parser=argparse.ArgumentParser();parser.add_argument('--book');parser.add_argument('--output',type=Path);args=parser.parse_args()
    books=list_books()
    if not args.book and len(books)!=1:raise SystemExit('请使用 --book 指定账本')
    data=snapshot(args.book or books[0]['id'])
    if args.output:
        with args.output.open('x',encoding='utf-8') as f:
            os.chmod(args.output,0o600);json.dump(data,f,ensure_ascii=False,allow_nan=False)
        print('已导出私有账本快照（不含附件文件）',file=sys.stderr)
    else:json.dump(data,sys.stdout,ensure_ascii=False,allow_nan=False)
if __name__=='__main__':main()
