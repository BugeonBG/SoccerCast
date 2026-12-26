import subprocess,os,time,json,hashlib,threading,functools,shutil,urllib.request as U
from http.server import SimpleHTTPRequestHandler as H,ThreadingHTTPServer as T
R=os.path.abspath('ht');os.makedirs(R+'/srv');bad=0
def B(o,v,x=''):subprocess.check_call(['go','build','-ldflags',f'-s -w -H windowsgui -X main.version={v} -X main.repo=x/y {x}','-o',o,'.'])
B(R+'/a.exe','1.6.0');B(R+'/srv/b.exe','1.6.1')
open(R+'/dead.go','w').write('package main\nimport ("os";"time")\nfunc main(){time.Sleep(time.Second);os.Exit(3)}\n');subprocess.check_call(['go','build','-o',R+'/srv/dead.exe',R+'/dead.go'])
def rel(v,n):
    b=open(f'{R}/srv/{n}','rb').read();json.dump({'version':v,'files':{'main':{'name':n,'size':len(b),'sha256':hashlib.sha256(b).hexdigest()}}},open(R+'/srv/latest.json','w'))
class Q(H):
    def log_message(s,*a):pass
threading.Thread(target=T(('127.0.0.1',7798),functools.partial(Q,directory=R+'/srv')).serve_forever,daemon=True).start()
def get(p):return json.load(U.urlopen('http://localhost:7780/'+p,timeout=2))
def cmd(**c):return U.urlopen(U.Request('http://localhost:7780/api/cmd',json.dumps(c).encode(),{'Content-Type':'application/json'}),timeout=5).status
def state():
    r=U.urlopen('http://localhost:7780/stream',timeout=5)
    while 1:
        l=r.readline().decode()
        if l.startswith('data: '):return json.loads(l[6:])
def wins():
    o=subprocess.run(['powershell','-NoProfile','-Command',"Get-CimInstance Win32_Process | ? { $_.CommandLine -like '*--app=http*' -and $_.CommandLine -notlike '*--type=*' } | % { $_.ProcessId }"],capture_output=True,text=True).stdout.split();return sorted(map(int,o))
def alive(p):return str(p) in subprocess.run(['tasklist','/FI',f'PID eq {p}','/NH'],capture_output=True,text=True).stdout
def ck(n,ok,x=''):
    global bad;bad+=not ok;print('OK ' if ok else '실패',n,x)
def ping():
    try:return get('api/ping')
    except Exception:return None
for case in('ok','dead'):
    print('==',case);d=f'{R}/{case} 폴더';os.makedirs(d+'/data');exe=d+'/SoccerCast.exe';shutil.copy(R+'/a.exe',exe);rel('1.6.0','b.exe')
    json.dump({'key':'','source':'screen','lan':True,'link':True,'seenVer':'1.6.0'},open(d+'/data/config.json','w'))
    P=subprocess.Popen([exe],env={**os.environ,'SOCCERCAST_DIR':d+'/data','SOCCERCAST_UPDATE_URL':'http://127.0.0.1:7798','SOCCERCAST_UPDATE_EVERY':'2','SOCCERCAST_RELAY':'tcp://127.0.0.1:1'})
    for _ in range(100):
        p0=ping()
        if p0:break
        time.sleep(.2)
    time.sleep(8);w0=wins();print('창',w0,p0);ck('창이 열림',len(w0)==1)
    cmd(cmd='manual');cmd(cmd='team',side=0,team={'name':'시험팀','short':'시험','color':'#D0202E'});cmd(cmd='screenStart');cmd(cmd='screenScore',n=0,m=0);cmd(cmd='screenScore',n=1,m=0);code=get('api/link')['code'];key=state()['lan']['urls'];print('투컴',len(key),'코드 길이',len(code))
    rel('1.6.1','b.exe' if case=='ok' else 'dead.exe')
    for _ in range(60):
        s=state()
        if s['update']['state']=='new':break
        time.sleep(.2)
    ck('새 버전 알림',s['update']['state']=='new',s['update']);t0=time.time();cmd(cmd='updNow')
    if case=='ok':
        last=time.time();gap=0;p=p0
        while time.time()-t0<60:
            q=ping()
            if q:gap=max(gap,time.time()-last);last=time.time();p=q
            if p['pid']!=p0['pid']:break
            time.sleep(.01)
        ck('새 버전으로 바뀜',p['ver']=='1.6.1' and p['pid']!=p0['pid'],f'{time.time()-t0:.1f}초, 가장 길게 끊긴 시간 {gap:.2f}초')
    else:
        while time.time()-t0<70 and state()['update']['state']!='fail':time.sleep(.3)
        ck('실패를 알리고 이전 것으로 계속',ping()==p0,state()['update'])
    time.sleep(9);q=ping();ck('9초 뒤에도 켜져 있음',bool(q));s=state();ck('점수와 팀 이름',s['score'][0]==1 and s['teams'][0]['name']=='시험팀');ck('초대 코드 그대로',get('api/link')['code']==code);ck('같은 창',wins()==w0,wins());ck('이전 프로그램',alive(P.pid)==(case!='ok'))
    ck('파일',open(exe,'rb').read()==open(R+('/srv/b.exe' if case=='ok' else '/a.exe'),'rb').read(),[x for x in os.listdir(d)])
    ck('.old/.new 정리',sorted(x for x in os.listdir(d) if x!='data')==['SoccerCast.exe'])
    if key:
        u=key[0].replace(key[0].split('/')[2].split(':')[0],'127.0.0.1');
        try:ck('투컴 주소',U.urlopen(u,timeout=5).status==200)
        except Exception as x:ck('투컴 주소',False,str(x))
    x=subprocess.run(['powershell','-NoProfile','-Command',f"$p=Get-Process -Id {w0[0]};'제목 '+$p.MainWindowTitle+' 핸들 '+$p.MainWindowHandle;$p.CloseMainWindow()"],capture_output=True,text=True,encoding='cp437',errors='replace');print('X 누르기',x.stdout.split(),x.stderr[:200]);time.sleep(5);print('창 남음',wins(),'프로그램',ping())
    for _ in range(60):
        if not ping():break
        time.sleep(.25)
    dead=not ping();ck('창을 닫으면 프로그램도 끝남',dead)
    if not dead:subprocess.run(['taskkill','/F','/PID',str(q['pid'])]);time.sleep(1)
    for w in wins():subprocess.run(['taskkill','/F','/T','/PID',str(w)],capture_output=True)
    time.sleep(1)
raise SystemExit(bad)
