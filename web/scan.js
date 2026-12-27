// 중계 화면을 0.4초마다 읽는 워커. 조작판이 가려져 있어도 멈추지 않는다.
importScripts('recog.js');
let M=null,boxes=null,last=null,lastAt=0,evalAt=0,black=0,live=false,base=null,cand=null,miss=0,ck=[],ckSent=0,seen=0,judged=0,find=null,found=null,tried=0,auto=null,aliveAt=0;
const model=fetch('model.json').then(r=>r.json()).then(j=>M=Recog.decode(j));
const cv=new OffscreenCanvas(8,8),cx=cv.getContext('2d',{willReadFrequently:true}),tiny=new OffscreenCanvas(32,18),tx=tiny.getContext('2d',{willReadFrequently:true});
const cmd=(c,x={})=>fetch('api/cmd',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({cmd:c,...x})}).then(r=>r.ok).catch(()=>false);
function crop(f,b,max=1600){const W=f.displayWidth,H=f.displayHeight,x=Math.round(b.x*W),y=Math.round(b.y*H),w=Math.max(4,Math.round(b.w*W)),h=Math.max(4,Math.round(b.h*H)),k=Math.min(1,max/w),a=Math.round(w*k),c=Math.max(4,Math.round(h*k));
 cv.width=a;cv.height=c;cx.drawImage(f,x,y,w,h,0,0,a,c);return cx.getImageData(0,0,a,c)}
function read(f){
 tx.drawImage(f,0,0,32,18);const t=tx.getImageData(0,0,32,18).data;let mx=0;for(let i=0;i<t.length;i+=4)mx=Math.max(mx,t[i],t[i+1],t[i+2]);black=mx<14?black+1:0;
 const FW=f.displayWidth,FH=f.displayHeight,o={size:[FW,FH]};if(!M)return o;
 if(auto&&auto.keep&&auto.n++%3===0){ // 찾는 동안에도 원래 자리에 다시 나타나는지 본다
  boxes=auto.keep;look(f,o,FW,FH);if(o.home?.value!=null&&o.away?.value!=null){auto=find=null;return o}boxes=null;return{size:[FW,FH],shot:o.shot}}
 if(find){const g=find;search(f,o);if(auto&&find===g&&++auto.m>5)find=null;return o}
 if(auto){hunt(f,o,FW,FH);return o}
 if(boxes)look(f,o,FW,FH);
 return o}
function look(f,o,FW,FH){
 const B=boxes,L=['home','away','clock'].filter(k=>B[k]),u=union(L.map(k=>B[k])),h=Math.max(...L.filter(k=>k!=='clock').map(k=>B[k].h),0)||B.clock.h,px=h*FH/FW;
 const g={x:Math.max(0,u.x-px*1.1),y:Math.max(0,u.y-h*.35)};g.w=Math.min(1,u.x+u.w+px*1.1)-g.x;g.h=Math.min(1,u.y+u.h+h*.35)-g.y;
 const im=crop(f,g),W=im.width,H=im.height,d=im.data,X0=Math.round(g.x*FW),Y0=Math.round(g.y*FH),to=b=>({x:(b.x*FW-X0)/W,y:(b.y*FH-Y0)/H,w:b.w*FW/W,h:b.h*FH/H}),back=b=>({x:(b.x*W+X0)/FW,y:(b.y*H+Y0)/FH,w:b.w*W/FW,h:b.h*H/FH});
 if(B.v!==2){ // 손으로 그렸거나 예전 버전에서 잡은 네모: 숫자에 맞춰 다듬는다
  const n={...B};let ok=true;for(const k of['home','away'])if(B[k]&&!B[k].fit){const q=Recog.snap(M,d,W,H,to(B[k]));if(q)n[k]={...back(q),fit:1};else ok=false}
  if(n.home?.fit!==B.home?.fit||n.away?.fit!==B.away?.fit){if(ok&&n.home&&n.away){if(Math.abs(n.home.h-n.away.h)<n.home.h*.15)n.v=2;else{delete n.home.fit;delete n.away.fit}}boxes=n;postMessage({snap:n})}}
 for(const[k,e]of[['home','away'],['away','home']]){const b=boxes[k];if(!b)continue;
  if(b.fit||boxes.v===2)o[k]=Recog.readNear(M,d,W,H,to(b),boxes[e]&&to(boxes[e]));else{const c=crop(f,b);o[k]=Recog.readScore(M,c.data,c.width,c.height)}}
 if(o.home?.weak&&(!o.away||o.away.weak||o.away.value==null))o.home={value:null,why:'unsure'};if(o.away?.weak&&(!o.home||o.home.weak||o.home.value==null))o.away={value:null,why:'unsure'};
 if(B.clock)o.clock=Recog.readTime(M,d,W,H,to(B.clock));
 o.shot=B.board?crop(f,B.board):im}
const union=l=>{const x=Math.min(...l.map(b=>b.x)),y=Math.min(...l.map(b=>b.y));return{x,y,w:Math.max(...l.map(b=>b.x+b.w))-x,h:Math.max(...l.map(b=>b.y+b.h))-y}};
// 점수판 전체를 감싼 네모 안에서 점수와 시계 자리를 찾는다. 같은 답이 두 번 나와야 인정한다
function search(f,o){const g=find,im=crop(f,g,1000),r=Recog.findBoard(M,im.data,im.width,im.height);tried++;o.shot=im;o.tried=tried;if(!r)return;
 const out=b=>b&&{x:g.x+b.x*g.w,y:g.y+b.y*g.h,w:b.w*g.w,h:b.h*g.h},n={v:2,board:g,home:out(r.home),away:out(r.away)};if(r.clock)n.clock=out(r.clock);
 const same=(a,b)=>Math.abs(a.x+a.w/2-b.x-b.w/2)<a.h*.35*g.h/g.w+.004&&Math.abs(a.y-b.y)<a.h*.2,p=found;
 if(p&&p.score.join()===r.score.join()&&same(p.b.home,n.home)&&same(p.b.away,n.away)){p.n++;if(!p.b.clock&&n.clock)p.b.clock=n.clock}else found={b:n,score:r.score,n:1};
 if(found.n>=2&&(found.b.clock||found.n>=5)){boxes=found.b;find=null;o.home={value:r.score[0]};o.away={value:r.score[1]};o.clock=r.sec;postMessage({found:boxes,score:r.score,sec:r.sec,auto:!!auto});auto=null}}
// 점수판을 저절로 찾는다. 전에 잡은 자리, 쿠팡플레이에서 흔한 자리, 화면 위쪽 차례로 훑는다.
// 시계까지 함께 읽혀야 점수판으로 본다. 관중석이나 광고판의 숫자를 점수로 잘못 알지 않게
const USUAL={x:.1,y:.14,w:.21,h:.11};
function places(p){const l=[];if(p)l.push(p,lim({x:p.x-p.w*.2,y:p.y-p.h*.4,w:p.w*1.4,h:p.h*1.8}));l.push(USUAL);for(let y=0;y<.31;y+=.06)for(let x=0;x<.73;x+=.12)l.push({x,y,w:.28,h:.13});return l}
const lim=b=>{const x=Math.max(0,b.x),y=Math.max(0,b.y);return{x,y,w:Math.min(1,b.x+b.w)-x,h:Math.min(1,b.y+b.h)-y}};
function hunt(f,o,FW,FH){const g=auto.l[auto.i++%auto.l.length],im=crop(f,g,1000),r=Recog.findBoard(M,im.data,im.width,im.height);tried++;o.tried=tried;if(!r)return;
 const h=r.home.h*g.h,u=h*FH/FW,x0=g.x+r.home.x*g.w,x1=g.x+(r.away.x+r.away.w)*g.w,y=g.y+r.home.y*g.h;
 for(const[k,v]of[[5.2,2.5],[11,2.5],[5.2,4.7]]){const q=lim({x:x0-u*k,y:y-h*.6,w:x1-x0+u*k*2,h:h*v}),c=crop(f,q,1000),t=Recog.findBoard(M,c.data,c.width,c.height);if(t&&t.sec!=null){find=q;found=null;auto.m=0;return}}}
// 같은 점수가 충분히 이어질 때만 인정한다
function judge(now){
 if(!live||!last||seen===judged)return;judged=seen;const h=last.home?.value,a=last.away?.value;
 if(h==null||a==null){if(++miss>=2)cand=null;return}miss=0;const k=h+':'+a;
 if(base===k){cand=null;return}
 if(!cand||cand.k!==k){cand={k,at:now,h,a,n:1};return}cand.n++;
 let need=3000;if(base){const[bh,ba]=base.split(':').map(Number),d=Math.abs(h-bh)+Math.abs(a-ba);need=d>1?12000:h+a>bh+ba?1800:6000}
 if(now-cand.at>=need&&cand.n>=3){const c=cand;cand=null;base=k;cmd('screenScore',{n:c.h,m:c.a}).then(ok=>{if(!ok&&base===k)base=null})}
}
function clock(now){const c=last?.clock;if(!live||c==null){return}
 ck.push([now,c]);while(ck.length&&now-ck[0][0]>4500)ck.shift();
 if(ck.length<6||now-ck[0][0]<3200)return;
 for(const[t,v]of ck)if(Math.abs((c-v)-(now-t)/1000)>1.25){ck=ck.slice(-1);return}
 if(now-ckSent>4000&&c!==ck[ck.length-2][1]){ckSent=now;cmd('screenClock',{n:c})}
}
onmessage=async e=>{const m=e.data;
 if(m.boxes!==undefined){boxes=m.boxes;find=auto=null;last=null}
 if(m.find!==undefined){find=m.find;auto=null;found=null;tried=0;boxes=null;last=null}
 if(m.auto!==undefined){auto=m.auto?{l:places(m.near),i:0,m:0,n:1,keep:m.keep||null}:null;find=found=null;tried=0;if(auto)boxes=null}
 if(m.live!==undefined){live=m.live;base=cand=null;ck=[];if(live)cmd('screenStart')}
 if(m.readable){await model;const r=m.readable.getReader();lastAt=performance.now();
  for(;;){const{done,value:f}=await r.read();if(done)break;const now=performance.now();lastAt=now;
   if(now-evalAt>=380){evalAt=now;try{last=read(f);seen++;clock(now)}catch(x){postMessage({error:String(x)})}}f.close()}
  live=false;postMessage({ended:true})}
};
setInterval(()=>{const now=performance.now();judge(now);
 if(live&&base&&last?.home?.value!=null&&last?.away?.value!=null&&now-aliveAt>15000){aliveAt=now;cmd('screenAlive')}
 if(!last)return;const st=black>12?'black':now-lastAt>10000?'still':find||auto?'find':!boxes?'nobox':last.home?.value==null||last.away?.value==null?'lost':'ok';
 postMessage({st,home:last.home,away:last.away,clock:last.clock,size:last.size,shot:last.shot,tried:last.tried,wait:!!cand,ready:!!base})},400);
