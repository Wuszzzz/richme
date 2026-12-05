#!/usr/bin/env python3
"""Exercise an isolated Docker server using synthetic financial data only.

Creates uniquely named containers/volumes and removes them on completion.
Never connects to the user's running server or uses the user's database.
"""
import argparse,concurrent.futures,decimal,json,os,pathlib,secrets,subprocess,time,urllib.request,urllib.error
urllib.request.install_opener(urllib.request.build_opener(urllib.request.ProxyHandler({})))

parser=argparse.ArgumentParser();parser.add_argument('--image',required=True);parser.add_argument('--output',default='production-checks.json');parser.add_argument('--workers',type=int,default=8);parser.add_argument('--pairs',type=int,default=20);parser.add_argument('--offsite',action='store_true');args=parser.parse_args()
assert 1<=args.workers<=32 and 1<=args.pairs<=100
root=pathlib.Path(__file__).resolve().parents[1];prefix='richme-check-'+secrets.token_hex(5);containers=[];volumes=[];report={'image':args.image,'synthetic_only':True,'checks':{},'load':{}}
docker=['docker'];token='';base=''
def run(parts,**kwargs):
    result=subprocess.run(docker+parts,capture_output=True,**kwargs)
    if result.returncode:raise RuntimeError('Docker operation failed: '+str(parts[:3])+' '+result.stderr.decode(errors='replace')[-700:])
    return result.stdout.decode().strip()
def volume(label):
    name=prefix+'-'+label;run(['volume','create',name]);volumes.append(name);return name
def start(label,data,restore=False):
    name=prefix+'-'+label;containers.append(name)
    command=['run','-d','--name',name,'--restart','unless-stopped','--read-only','--cap-drop','ALL','--security-opt','no-new-privileges:true','--tmpfs','/tmp:rw,noexec,nosuid,size=64m','-p','127.0.0.1::8080','-v',data+':/data',args.image]
    if restore:command+=['ledger','serve','--data-dir','/data/restored','--web-dir','/app/web','--listen','0.0.0.0:8080']
    run(command);port=run(['port',name,'8080/tcp']).split(':')[-1];url='http://127.0.0.1:'+port
    wait_ready(url);return name,url,port
def wait_ready(url):
    deadline=time.monotonic()+40
    while time.monotonic()<deadline:
        try:
            with urllib.request.urlopen(url+'/readyz',timeout=3) as r:
                if r.status==200:return
        except (OSError,urllib.error.URLError):pass
        time.sleep(.2)
    raise RuntimeError('Isolated server failed readiness')
def call(path,body=None,method=None,want=200,headers=None):
    h={'Content-Type':'application/json',**({'Authorization':'Bearer '+token} if token else {}),**(headers or {})}
    request=urllib.request.Request(base+path,data=None if body is None else json.dumps(body).encode(),method=method or ('POST' if body is not None else 'GET'),headers=h)
    started=time.monotonic()
    try:
        with urllib.request.urlopen(request,timeout=30) as r:status=r.status;data=json.load(r)
    except urllib.error.HTTPError as e:status=e.code;data=json.load(e)
    if status!=want:raise RuntimeError('Unexpected HTTP status for '+path.split('?')[0]+': '+str(status))
    return data,(time.monotonic()-started)*1000
def balance(book,account):
    rows=call('/api/books/'+book+'/native/rows/AccountBalance?limit=500')[0]['rows'];return decimal.Decimal(str(next(r['Balance'] for r in rows if r['AccountID']==account))).quantize(decimal.Decimal('.01'))
def mcp_status(url,key):
    req=urllib.request.Request(url+'/mcp',data=json.dumps({'jsonrpc':'2.0','id':1,'method':'tools/call','params':{'name':'richme_status','arguments':{}}}).encode(),headers={'Content-Type':'application/json','Accept':'application/json, text/event-stream','X-API-Key':key})
    with urllib.request.urlopen(req,timeout=10) as response:data=json.load(response)
    assert not data['result'].get('isError');return json.loads(data['result']['content'][0]['text'])
def fingerprint(book):
    objects=call('/api/books/'+book+'/native/objects')[0]['objects'];totals={}
    for name in ['Account','Trans','TransDetail','FundPrice','Annex']:
        if any(o['name']==name and o['available'] for o in objects):totals[name]=call('/api/books/'+book+'/native/rows/'+name+'?limit=1')[0]['total']
    return totals
try:
    source=volume('source');server,base,port=start('server',source)
    uid=int(run(['exec',server,'id','-u']));assert uid!=0;report['checks']['non_root_read_only']=True
    smoke=subprocess.run(['python3',str(root/'tools/smoke-release.py'),port],capture_output=True,text=True)
    if smoke.returncode:raise RuntimeError('Financial regression failed: '+smoke.stderr[-1500:])
    report['checks']['financial_regression']=True
    creds={'username':'qa','password':'synthetic-release-test-only'};token=call('/api/login',creds)[0]['token'];book=call('/api/books')[0][0]['id'];native='/api/books/'+book+'/native'
    accounts=call(native+'/rows/Account?limit=500')[0]['rows'];cash=next(r['AccountID'] for r in accounts if r['AccountName']=='cash')
    categories=call(native+'/rows/Subject?limit=500')[0]['rows'];income=next(r['SubjectID'] for r in categories if r['SubjectName']=='income');expense=next(r['SubjectID'] for r in categories if r['SubjectName']=='expense')
    initial=balance(book,cash);latencies=[];read_latencies=[]
    def worker(number):
        timings=[]
        for i in range(args.pairs):
            for kind,amount,category in [('income','1.23',income),('expense','0.23',expense)]:
                data={'kind':kind,'date':'2026-12-05','account_id':cash,'category_id':category,'amount':amount,'remark':'synthetic-production-load','request_id':f'{prefix}-{number}-{i}-{kind}'}
                first,elapsed=call(native+'/transactions',data,want=201);again,replayed=call(native+'/transactions',data,want=201);assert first['id']==again['id'];timings.extend([elapsed,replayed])
            _,elapsed=call(native+'/journal?start=2026-01-01&end=2026-12-31&limit=20');read_latencies.append(elapsed)
        return timings
    started=time.monotonic()
    with concurrent.futures.ThreadPoolExecutor(max_workers=args.workers) as executor:
        for timings in executor.map(worker,range(args.workers)):latencies.extend(timings)
    duration=time.monotonic()-started;expected=initial+args.workers*args.pairs
    assert balance(book,cash)==expected,'Financial balance changed under concurrent replay'
    assert call(native+'/rows/Trans?search=synthetic-production-load&limit=1')[0]['total']==args.workers*args.pairs*2
    ordered=sorted(latencies);report['load']={'workers':args.workers,'unique_transactions':args.workers*args.pairs*2,'write_requests_including_replays':len(latencies),'reads':len(read_latencies),'duration_seconds':round(duration,3),'write_p95_ms':round(ordered[int(len(ordered)*.95)],2),'write_max_ms':round(max(latencies),2),'requests_per_second':round((len(latencies)+len(read_latencies))/duration,2),'http_errors':0,'balance_verified':True}
    report['checks']['concurrent_writes_and_idempotency']=True
    key=call('/api/me/mcp-keys',{'name':'synthetic restore key','scope':'read','days':1},want=201)[0]['api_key'];assert mcp_status(base,key)['scope']=='read'
    archive=call('/api/server/backups',{},want=201)[0]['name'];expected_counts=fingerprint(book)
    health=call('/api/server/health')[0];assert health['status']=='ok' and health['checks']['backup']=='ok';report['checks']['health_and_scheduled_backup']=True
    locked=subprocess.run(docker+['run','--rm','-v',source+':/data',args.image,'ledger','backup','--data-dir','/data'],capture_output=True,text=True);assert locked.returncode!=0 and 'already in use' in locked.stderr;report['checks']['single_instance_lock']=True
    # Trigger an ordinary process exit from inside the container. Docker's
    # restart policy must recover without a manual `docker start`.
    previous=int(run(['inspect','-f','{{.RestartCount}}',server]));run(['exec',server,'sh','-c','kill -TERM 1']);deadline=time.monotonic()+30
    while int(run(['inspect','-f','{{.RestartCount}}',server]))<=previous:
        if time.monotonic()>deadline:raise RuntimeError('Container did not automatically restart')
        time.sleep(.2)
    # Docker may allocate a different port when a random host port is used.
    # Production uses the fixed 18770 binding; this test must rediscover its
    # isolated ephemeral port after the automatic restart.
    for _ in range(50):
        mapped=run(['port',server,'8080/tcp'])
        if mapped:base='http://127.0.0.1:'+mapped.split(':')[-1];break
        time.sleep(.1)
    wait_ready(base);assert balance(book,cash)==expected;assert mcp_status(base,key)['scope']=='read';report['checks']['automatic_restart_and_persistence']=True
    restored=volume('restored');run(['run','--rm','-v',source+':/source:ro','-v',restored+':/data',args.image,'ledger','restore','--archive','/source/backups/'+archive,'--data-dir','/data/restored'])
    run(['run','--rm','-v',restored+':/data',args.image,'ledger','verify','--data-dir','/data/restored'])
    restored_server,restored_url,_=start('restored-server',restored,True);original_url=base;base=restored_url;token=call('/api/login',creds)[0]['token'];assert balance(book,cash)==expected;assert fingerprint(book)==expected_counts;assert mcp_status(base,key)['scope']=='read';base=original_url;token=call('/api/login',creds)[0]['token'];report['checks']['independent_restore_accounts_keys_and_financial_data']=True
    if args.offsite:
        repository=volume('encrypted-repository');passwords=volume('password');recovered=volume('offsite-recovered')
        run(['run','--rm','-i','-v',passwords+':/secrets','alpine:3.23','sh','-c','umask 077; cat > /secrets/password'],input=secrets.token_hex(32).encode())
        restic=['run','--rm','-i','-v',repository+':/repository','-v',passwords+':/run/secrets:ro','-e','RESTIC_REPOSITORY=/repository','-e','RESTIC_PASSWORD_FILE=/run/secrets/password']
        run(restic+['restic/restic:0.18.1','init'])
        run(restic+['-v',source+':/data:ro','-e','RICHME_BACKUP_SOURCE=/data/backups','-e','RICHME_BACKUP_HOST=synthetic-production','--entrypoint','/bin/sh','restic/restic:0.18.1'],input=(root/'deploy/linux/backup-offsite.sh').read_bytes())
        run(restic+['-v',recovered+':/restore','restic/restic:0.18.1','restore','latest','--tag','richme','--host','synthetic-production','--target','/restore'])
        checked=volume('offsite-verified');run(['run','--rm','-v',recovered+':/source:ro','-v',checked+':/data',args.image,'ledger','restore','--archive','/source/data/backups/'+archive,'--data-dir','/data/restored']);run(['run','--rm','-v',checked+':/data',args.image,'ledger','verify','--data-dir','/data/restored']);report['checks']['encrypted_repository_roundtrip']=True
    report['status']='passed'
except Exception as error:
    report['status']='failed';report['error']=str(error)
    report['container_diagnostics']={}
    for name in containers:
        result=subprocess.run(docker+['inspect','--format','{{.State.Status}} restart={{.RestartCount}} ports={{json .NetworkSettings.Ports}}',name],capture_output=True,text=True)
        report['container_diagnostics'][name]=result.stdout.strip()
    raise
finally:
    pathlib.Path(args.output).write_text(json.dumps(report,indent=2)+'\n')
    for name in reversed(containers):subprocess.run(docker+['rm','-f',name],capture_output=True)
    for name in reversed(volumes):subprocess.run(docker+['volume','rm',name],capture_output=True)
    print(json.dumps(report))
