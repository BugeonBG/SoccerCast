# 설명서에 넣을 화면을 찍는다. 가상의 팀과 선수, 직접 그린 그림만 쓴다
# 사용법: python3 shots.py 방송프로그램 매니저프로그램 결과폴더   (리눅스, xvfb-run 안에서)
import subprocess,os,sys,time,shutil,json,base64,threading,functools,io,urllib.request as U
from http.server import SimpleHTTPRequestHandler as H,ThreadingHTTPServer as T
from playwright.sync_api import sync_playwright
from PIL import Image
HOST,MGR,OUT=sys.argv[1:4];ME=os.path.dirname(os.path.abspath(__file__));os.makedirs(OUT,exist_ok=True)
for d in('/tmp/mnA','/tmp/mnB','/tmp/mnP'):shutil.rmtree(d,ignore_errors=True)
class Q(H):
    def log_message(s,*a):pass
T.allow_reuse_address=True;threading.Thread(target=T(('127.0.0.1',7799),functools.partial(Q,directory=ME)).serve_forever,daemon=True).start()
br=subprocess.Popen(['python3','/tmp/broker.py','1901'],stdout=subprocess.DEVNULL) if os.path.exists('/tmp/broker.py') else None;time.sleep(.5)
E={**os.environ,'SOCCERCAST_NOBROWSER':'1','SOCCERCAST_UPDATE_URL':'http://127.0.0.1:1','SOCCERCAST_RELAY':'tcp://127.0.0.1:1901'}
P=[subprocess.Popen([b],env={**E,'SOCCERCAST_DIR':d},stdout=subprocess.DEVNULL) for b,d in((HOST,'/tmp/mnA'),(MGR,'/tmp/mnB'))];time.sleep(1.8)
def post(u,c):return U.urlopen(U.Request('http://127.0.0.1:7780/'+u,json.dumps(c).encode(),{'Content-Type':'application/json'})).read()
cmd=lambda **c:post('api/cmd',c)
def save(b,name,box=None,w=None):
    im=Image.open(io.BytesIO(b)).convert('RGB')
    if box:im=im.crop(box)
    if w and im.width>w:im=im.resize((w,round(im.height*w/im.width)),Image.LANCZOS)
    im.save(f'{OUT}/{name}.jpg',quality=84,optimize=True)
X=[('한빛 FC','한빛','#1F4FC4','4-2-3-1','강이든 서도윤 백시우 노건우 오지안 문하람 차은호 임태오 류해솔 남가온 윤새벽'),('바다 유나이티드','바다','#E4572E','4-3-3','신우주 권하늘 주이안 홍로운 마루한 고은결 배산들 안누리 전아라 조한울 유푸름')]
try:
  with sync_playwright() as p:
    cx=p.chromium.launch_persistent_context('/tmp/mnP',executable_path='/usr/bin/google-chrome',headless=False,args=['--auto-select-tab-capture-source-by-title=COUPANG'],viewport={'width':1480,'height':960});cx.grant_permissions(['clipboard-read','clipboard-write']) if 0 else None
    g=cx.new_page();W=g.wait_for_timeout;J=g.evaluate;g.on('dialog',lambda d:d.accept())
    s=g.context.new_page();s.set_viewport_size({'width':600,'height':560});s.set_content('<body style="margin:0;background:transparent"><div style="width:450px">'+open(ME+'/mascot.svg').read()+'</div></body>');s.wait_for_timeout(300);m=s.locator('svg').screenshot(omit_background=True);s.close()
    g.goto('http://localhost:7780/');W(1500);save(g.screenshot(),'first');cl=lambda:[J(f"$('#{d}').open&&$('#{d}').close()") for d in('dNote','dPick')]
    cl();cmd(cmd='manual');post('api/mascot',{'png':base64.b64encode(m).decode()})
    for i,(n,sh,c,f,l) in enumerate(X):
        cmd(cmd='team',side=i,team={'name':n,'short':sh,'color':c});cmd(cmd='lineup',side=i,team={'formation':f,'coach':'','xi':[{'num':[1,2,4,5,3,6,8,7,10,11,9][k],'name':x} for k,x in enumerate(l.split())],'bench':[{'num':12+k,'name':x} for k,x in enumerate((['구름찬','진솔빛','하도담'],['소나기','별하랑','도라온'])[i])]})
    cmd(cmd='league',s='연습 리그');cmd(cmd='status',s='2H');cmd(cmd='clockSet',n=63*60+12);W(500)
    ids=J("S.teams.map(t=>t.xi.map(p=>p.id))");bn=J("S.teams.map(t=>t.bench.map(p=>p.id))")
    for q in((0,'goal',10,8),(1,'goal',9,7),(0,'yellow',5,0)):cmd(cmd='event',silent=True,event={'kind':q[1],'side':q[0],'pid':ids[q[0]][q[2]],**({'aid':ids[q[0]][q[3]]} if q[3] else {})})
    V=json.loads(J('JSON.stringify(S.view)'));view=lambda **x:(cmd(cmd='view',view={**V,**x}),W(600))
    o=cx.new_page();o.set_viewport_size({'width':1920,'height':1080});o.goto('http://localhost:7780/overlay?preview');o.wait_for_timeout(1200)
    shot=lambda n,**k:save(o.screenshot(),n,w=1200,**k)
    # 방송 화면
    view(goalSec=6);shot('side');view(sideTeam='one');shot('one');view(scene='pred');[cmd(cmd='predAdd',preds=[{'name':a,'kind':'score','h':h,'a':b}]) for a,h,b in(('먼지',2,1),('구름빵',2,1),('새벽별',1,1),('노을빛',3,1))];[cmd(cmd='predAdd',preds=[{'name':a,'kind':'wdl','pick':k}]) for a,k in(('축구왕',0),('햇살',0),('바람',2),('파도',1))];W(900);shot('pred');view(scene='board');shot('board');view(scene='lineup');shot('full');view(scene='bug');shot('bug')
    view(goalSec=6);o.bring_to_front();o.evaluate("void sim('goal')");o.wait_for_timeout(1000);shot('goal1');o.wait_for_function("flying&&$('#fly').childElementCount",timeout=9000);o.wait_for_timeout(690);shot('goal2');o.wait_for_timeout(700);shot('goal3');o.wait_for_function('!real',timeout=20000)
    o.evaluate("void sim('yellow')");o.wait_for_timeout(1200);shot('card');o.wait_for_function('!real',timeout=20000);o.evaluate("void sim('sub')");o.wait_for_timeout(1000);shot('sub');o.wait_for_function('!real',timeout=20000)
    for st in 'shirt night vivid white locker sticker list card chalk neon clear band'.split():view(style=st);b=o.screenshot();save(b,'st_'+st,(0,20,560,1060),w=280)
    view()
    # 조작판
    g.bring_to_front();tab=lambda t:(J(f"nav('{t}');scrollTo(0,0)"),W(500));full=lambda n,box=None:save(g.screenshot(full_page=True),n,box)
    tab('game');full('p_game',(0,0,1465,950));tab('sched');W(1500);J("$('#epT').value='';scrollTo(0,0)");save(g.screenshot(),'p_sched');tab('lineup');full('p_lineup',(250,60,965,760));tab('kit');W(700);full('p_kit',(250,60,965,740))
    tab('look');hb=lambda i:round(J(f"document.querySelectorAll('.tab[data-t=look] .box')[{i}].getBoundingClientRect().bottom+scrollY"));full('p_look',(250,60,965,hb(2)+14));full('p_alert',(250,hb(2)+2,965,hb(3)+14));tab('color');full('p_color',(250,60,965,960));tab('save');full('p_save',(250,60,965,700));tab('pred');full('p_pred',(250,60,965,820));tab('obs');J("$('#obs2').open=false");full('p_obs',(250,60,965,620));tab('set');full('p_set',(250,60,965,800))
    tab('look');g.click('#mvB');W(1500);save(g.screenshot(),'p_move',(120,20,1360,940));J("$('#dMove').close()");g.click('#tsB');W(1200);f=[x for x in g.frames if 'preview' in x.url and x!=g.main_frame][-1];g.click('#dTest [data-k=goal]');W(3300);save(g.screenshot(),'p_test',(120,20,1360,940));J("$('#dTest').close()")
    # 중계 창 연결
    pr=cx.new_page();pr.set_viewport_size({'width':1280,'height':860});pr.goto('http://127.0.0.1:7799/practice_window.html');pr.evaluate('seek(12*60+20,1)');pr.wait_for_timeout(700);cmd(cmd='deleteEvent',key=J("S.events.find(e=>e.side===1&&e.kind==='goal').key"));g.bring_to_front();tab('alert');full('p_alerttab',(250,60,965,620));g.click('#capB')
    for _ in range(300):
        if J("$('#dScan').open&&!$('#goScan').disabled"):break
        W(100)
    save(g.screenshot(),'p_scan',(120,20,1360,940));g.click('#goScan');W(1500);save(g.screenshot(),'p_cap',(960,70,1480,690))
    # 매니저
    tab('mgr');g.click('#mgB');W(900);code=J("api('api/link').then(r=>r.code)");n=cx.new_page();n.goto('http://localhost:7782/');n.wait_for_timeout(1200);save(n.screenshot(),'m_join',(0,0,1480,620));n.fill('#jnC',code);n.fill('#jnN','민수');n.click('#jnF .pri');n.wait_for_timeout(2600);save(n.screenshot(),'m_game');g.bring_to_front();W(400);full('p_mgr',(250,60,965,700))
    cx.close()
finally:
    for q in P+([br] if br else []):q.kill()
