# 배포된 실제 파일을 윈도우에서 켜서 점검한다
import subprocess,os,time,json,hashlib,shutil,threading,urllib.request as U
R=r'C:\chk';os.makedirs(R,exist_ok=True);bad=0;REL='https://github.com/BugeonBG/SoccerCast/releases/'
def ck(n,ok,x=''):
    global bad;bad+=not ok;print('OK ' if ok else '실패',n,x,flush=True)
def dl(u,p):open(p,'wb').write(U.urlopen(u,timeout=60).read())
shutil.copy('src/dist/latest.json',R+'/latest.json');L=json.load(open(R+'/latest.json'));print('시험 버전',L['version'])
F={}
for k,f in L['files'].items():
    p=os.path.join(R,f['name']);shutil.copy('src/dist/'+f['name'],p);b=open(p,'rb').read();F[k]=p;ck('해시 '+f['name'],hashlib.sha256(b).hexdigest()==f['sha256'] and len(b)==f['size'],len(b))
OLD=R+'/old.exe';dl(REL+'download/v1.10.0/SoccerCast.exe',OLD)
# 백신
import glob
mp=(sorted(glob.glob(r'C:\ProgramData\Microsoft\Windows Defender\Platform\*\MpCmdRun.exe')) or [r'C:\Program Files\Windows Defender\MpCmdRun.exe'])[-1]
subprocess.run([mp,'-SignatureUpdate'],capture_output=True);print(subprocess.run(['powershell','-NoProfile','-Command','(Get-MpComputerStatus).AntivirusSignatureVersion'],capture_output=True,text=True).stdout.strip())
open(R+r'\eicar.txt','w').write('X5O!P%@AP[4\\PZX54(P^)7CC)7}$EICAR-'+'STANDARD-ANTIVIRUS-TEST-FILE!$H+H*')
for k,p in [('검사기 확인',R+r'\eicar.txt')]+list(F.items()):
    r=subprocess.run([mp,'-Scan','-ScanType','3','-File',p,'-DisableRemediation'],capture_output=True,text=True,errors='replace');ck('디펜더 '+os.path.basename(p),r.returncode==(2 if 'eicar' in p else 0) and 'skipped' not in r.stdout,(r.returncode,r.stdout.strip().splitlines()[-1:]))
def get(p,port=7780):return json.load(U.urlopen(f'http://localhost:{port}/'+p,timeout=2))
def cmd(port=7780,**c):return U.urlopen(U.Request(f'http://localhost:{port}/api/cmd',json.dumps(c).encode(),{'Content-Type':'application/json'}),timeout=8).status
def state(port=7780):
    r=U.urlopen(f'http://localhost:{port}/stream',timeout=5)
    while 1:
        l=r.readline().decode()
        if l.startswith('data: '):
            d=json.loads(l[6:])
            if 'teams' in d:return d
def wins():
    o=subprocess.run(['powershell','-NoProfile','-Command',"Get-CimInstance Win32_Process | ? { $_.CommandLine -like '*--app=http*' -and $_.CommandLine -notlike '*--type=*' } | % { $_.ProcessId }"],capture_output=True,text=True).stdout.split();return sorted(map(int,o))
def ping(port=7780):
    try:return get('api/ping',port)
    except Exception:return None
def wait(f,t):
    e=time.time()+t
    while time.time()<e:
        try:
            v=f()
            if v:return v
        except Exception:pass
        time.sleep(.2)
import http.server,functools
class H(http.server.SimpleHTTPRequestHandler):
    def log_message(s,*a):pass
sv=http.server.ThreadingHTTPServer(('127.0.0.1',7999),functools.partial(H,directory='src/dist'));threading.Thread(target=sv.serve_forever,daemon=True).start();os.environ['SOCCERCAST_UPDATE_URL']='http://127.0.0.1:7999'
print('== 1.10.0에서 새 버전으로 켜 둔 채 업데이트')
d=R+'/중계 프로그램';os.makedirs(d+'/data');exe=d+'/SoccerCast.exe';shutil.copy(OLD,exe);json.dump({'key':'','source':'screen','noUpdate':True,'link':True,'lan':True,'seenVer':'1.10.0'},open(d+'/data/config.json','w'))
P=subprocess.Popen([exe],env={**os.environ,'SOCCERCAST_DIR':d+'/data'});p0=wait(ping,30);time.sleep(8);w0=wins();ck('1.10.0 창이 열림',len(w0)==1,p0)
cmd(cmd='manual');cmd(cmd='team',side=0,team={'name':'시험팀','short':'시험','color':'#D0202E'});cmd(cmd='screenStart');cmd(cmd='screenScore',n=0,m=0);cmd(cmd='screenScore',n=1,m=0);code=get('api/link')['code']
cmd(cmd='updCheck') if 0 else None
cmd(cmd='updNow');t0=time.time();gap=0;last=t0;p=p0
while time.time()-t0<90:
    q=ping()
    if q:gap=max(gap,time.time()-last);last=time.time();p=q
    if p['pid']!=p0['pid']:break
    time.sleep(.02)
ck('배포 버전으로 바뀜',p['ver']==L['version'],f'{time.time()-t0:.1f}초, 끊긴 시간 {gap:.2f}초');time.sleep(9);s=state()
ck('점수와 팀 이름',s['score'][0]==1 and s['teams'][0]['name']=='시험팀');ck('초대 코드 그대로',get('api/link')['code']==code);ck('같은 창',wins()==w0);ck('파일이 배포본과 같음',open(exe,'rb').read()==open(F['main'],'rb').read(),sorted(x for x in os.listdir(d) if x!='data'))
print('== 매니저 (실제 공개 중계 서버)')
md=R+'/mgr';os.makedirs(md);M=subprocess.Popen([F['manager']],env={**os.environ,'SOCCERCAST_DIR':md,'SOCCERCAST_NOBROWSER':'1'});wait(lambda:ping(7782),20)
wait(lambda:get('api/link')['net'],40);print('방송 쪽 중계 서버',get('api/link').get('net'))
cmd(7782,cmd='linkJoin',s=code,name='점검') if 0 else None
from playwright.sync_api import sync_playwright
err=[]
with sync_playwright() as pw:
    for ch in('msedge','chrome'):
        try:b=pw.chromium.launch(channel=ch)
        except Exception as x:print(ch,'없음',str(x)[:80]);continue
        c=b.new_context(viewport={'width':1480,'height':960},accept_downloads=True)
        def pg(u):
            g=c.new_page();g.on('pageerror',lambda e:err.append((ch,u,str(e)[:200])));g.on('console',lambda m:m.type=='error' and 'favicon' not in m.location.get('url','') and err.append((ch,u,m.text[:200])));g.on('dialog',lambda x:x.accept());g.goto(u);g.wait_for_timeout(1500);return g
        o=pg('http://localhost:7780/overlay');g=pg('http://localhost:7780/');g.evaluate("for(const d of ['dNote','dPick'])$('#'+d).open&&$('#'+d).close()")
        for k in g.evaluate("$$('#nav button').filter(b=>!b.hidden).map(b=>b.dataset.n)"):g.evaluate('k=>nav(k)',k);g.wait_for_timeout(250)
        ck(ch+' 글꼴',g.evaluate("document.fonts.ready.then(()=>[...document.fonts].filter(f=>f.status==='error').length)")==0 and o.evaluate("[...document.fonts].filter(f=>f.status==='loaded').length")>1)
        n=pg('http://localhost:7780/manual');ck(ch+' 설명서 그림',n.evaluate("[...document.images].filter(i=>!i.naturalWidth).length")==0)
        with n.expect_download() as dd:n.click('.bt')
        ck(ch+' PDF 받기',os.path.getsize(dd.value.path())>4e6,dd.value.suggested_filename)
        if ch=='msedge':
            m=pg('http://localhost:7782/');m.fill('#jnC',code);m.fill('#jnN','점검');t=time.time();m.click('#jnF .pri')
            try:m.wait_for_function("S.link.state==='ok'",timeout=40000);ck('매니저 연결',True,f'{time.time()-t:.1f}초')
            except Exception:ck('매니저 연결',False,m.evaluate('S.link.state'))
            t=time.time();m.evaluate("cmd('event',{event:{kind:'yellow',side:1,player:'시험'}})");v=wait(lambda:any(e['kind']=='yellow' for e in state()['events']),15);ck('매니저가 누른 카드가 방송에',bool(v),f'{time.time()-t:.1f}초')
        g.evaluate("void 0");f=[x for x in g.frames if 'preview' in x.url][0]
        for k in 'goal late own yellow red sub cancel var winners pred ht added pens'.split():
            f.evaluate(f"void sim('{k}')");g.wait_for_timeout(1500)
        f.wait_for_function('!real',timeout=120000);ck(ch+' 시험 알림 13가지',True);b.close()
ck('화면 오류 없음',not err,err[:6])
def res(pid):return subprocess.run(['powershell','-NoProfile','-Command',f'$p=Get-Process -Id {pid};"$([math]::Round($p.WorkingSet64/1MB))MB CPU $([math]::Round($p.CPU,1))s"'],capture_output=True,text=True).stdout.strip()
print('자원',res(ping()['pid']));con=subprocess.run(['powershell','-NoProfile','-Command',f"Get-NetTCPConnection -OwningProcess {ping()['pid']} | % {{ \"$($_.State) $($_.LocalAddress):$($_.LocalPort) > $($_.RemoteAddress):$($_.RemotePort)\" }} | sort -Unique"],capture_output=True,text=True).stdout;print(con)
M.kill()
x=subprocess.run(['powershell','-NoProfile','-Command',f"(Get-Process -Id {w0[0]}).CloseMainWindow()"],capture_output=True,text=True);print('X 누르기',x.stdout.strip());ck('창을 닫으면 프로그램도 끝남',bool(wait(lambda:not ping(),40)))
print('== 새로 받은 세 파일을 처음 켜기')
for k,port in(('main',7780),('test',7780),('manager',7782)):
    dd=f'{R}/first_{k}';os.makedirs(dd);q=subprocess.Popen([F[k]],env={**os.environ,'SOCCERCAST_DIR':dd});v=wait(lambda:ping(port),30);time.sleep(5);ck('처음 켜기 '+k,bool(v) and v['ver']==L['version'] and len(wins())>=1,(v,len(wins())))
    for w in wins():subprocess.run(['powershell','-NoProfile','-Command',f"(Get-Process -Id {w}).CloseMainWindow()"],capture_output=True)
    ck('창을 닫으면 끝남 '+k,bool(wait(lambda:not ping(port),40)))
    if q.poll() is None:q.kill()
    time.sleep(1)
print('실패 수',bad);raise SystemExit(bad>0)
