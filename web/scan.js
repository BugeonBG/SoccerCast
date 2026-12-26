// 중계 화면을 0.4초마다 읽는 워커. 조작판이 가려져 있어도 멈추지 않는다.
importScripts('recog.js');
let M=null,boxes=null,last=null,lastAt=0,evalAt=0,black=0,live=false,base=null,cand=null,miss=0,ck=[],ckSent=0,seen=0,judged=0,find=null,found=null,tried=0;
const model=fetch('model.json').then(r=>r.json()).then(j=>M=Recog.decode(j));
const cv=new OffscreenCanvas(8,8),cx=cv.getContext('2d',{willReadFrequently:true}),tiny=new OffscreenCanvas(32,18),tx=tiny.getContext('2d',{willReadFrequently:true});
const cmd=(c,x={})=>fetch('api/cmd',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({cmd:c,...x})}).then(r=>r.ok).catch(()=>false);
function crop(f,b,max=1600){const W=f.displayWidth,H=f.displayHeight,x=Math.round(b.x*W),y=Math.round(b.y*H),w=Math.max(4,Math.round(b.w*W)),h=Math.max(4,Math.round(b.h*H)),k=Math.min(1,max/w),a=Math.round(w*k),c=Math.max(4,Math.round(h*k));
 cv.width=a;cv.height=c;cx.drawImage(f,x,y,w,h,0,0,a,c);return cx.getImageData(0,0,a,c)}
function read(f){
 tx.drawImage(f,0,0,32,18);const t=tx.getImageData(0,0,32,18).data;let mx=0;for(let i=0;i<t.length;i+=4)mx=Math.max(mx,t[i],t[i+1],t[i+2]);black=mx<14?black+1:0;
 const FW=f.displayWidth,FH=f.displayHeight,o={size:[FW,FH]};if(!M)return o;
 if(find){search(f,o);return o}
 if(!boxes)return o;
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
 o.shot=B.board?crop(f,B.board):im;
 return o}
const union=l=>{const x=Math.min(...l.map(b=>b.x)),y=Math.min(...l.map(b=>b.y));return{x,y,w:Math.max(...l.map(b=>b.x+b.w))-x,h:Math.max(...l.map(b=>b.y+b.h))-y}};
// 점수판 전체를 감싼 네모 안에서 점수와 시계 자리를 찾는다. 같은 답이 두 번 나와야 인정한다
function search(f,o){const g=find,im=crop(f,g,1000),r=Recog.findBoard(M,im.data,im.width,im.height);tried++;o.shot=im;o.tried=tried;if(!r)return;
 const out=b=>b&&{x:g.x+b.x*g.w,y:g.y+b.y*g.h,w:b.w*g.w,h:b.h*g.h},n={v:2,board:g,home:out(r.home),away:out(r.away)};if(r.clock)n.clock=out(r.clock);
 const same=(a,b)=>Math.abs(a.x+a.w/2-b.x-b.w/2)<a.h*.35*g.h/g.w+.004&&Math.abs(a.y-b.y)<a.h*.2,p=found;
 if(p&&p.score.join()===r.score.join()&&same(p.b.home,n.home)&&same(p.b.away,n.away)){p.n++;if(!p.b.clock&&n.clock)p.b.clock=n.clock}else found={b:n,score:r.score,n:1};
 if(found.n>=2&&(found.b.clock||found.n>=5)){boxes=found.b;find=null;o.home={value:r.score[0]};o.away={value:r.score[1]};o.clock=r.sec;postMessage({found:boxes})}}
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
 if(m.boxes!==undefined){boxes=m.boxes;find=null;last=null}
 if(m.find!==undefined){find=m.find;found=null;tried=0;boxes=null;last=null}
 if(m.live!==undefined){live=m.live;base=cand=null;ck=[];if(live)cmd('screenStart')}
 if(m.readable){await model;const r=m.readable.getReader();lastAt=performance.now();
  for(;;){const{done,value:f}=await r.read();if(done)break;const now=performance.now();lastAt=now;
   if(now-evalAt>=380){evalAt=now;try{last=read(f);seen++;clock(now)}catch(x){postMessage({error:String(x)})}}f.close()}
  live=false;postMessage({ended:true})}
};
setInterval(()=>{const now=performance.now();judge(now);
 if(!last)return;const st=black>12?'black':now-lastAt>10000?'still':find?'find':!boxes?'nobox':last.home?.value==null||last.away?.value==null?'lost':'ok';
 postMessage({st,home:last.home,away:last.away,clock:last.clock,size:last.size,shot:last.shot,tried:last.tried,wait:!!cand,ready:!!base})},400);
