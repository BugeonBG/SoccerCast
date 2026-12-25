// 중계 화면을 0.4초마다 읽는 워커. 조작판이 가려져 있어도 멈추지 않는다.
importScripts('recog.js');
let M=null,boxes=null,last=null,lastAt=0,evalAt=0,black=0,live=false,base=null,cand=null,miss=0,ck=[],ckSent=0,seen=0,judged=0;
const model=fetch('model.json').then(r=>r.json()).then(j=>M=Recog.decode(j));
const cv=new OffscreenCanvas(8,8),cx=cv.getContext('2d',{willReadFrequently:true}),tiny=new OffscreenCanvas(32,18),tx=tiny.getContext('2d',{willReadFrequently:true});
const cmd=(c,x={})=>fetch('api/cmd',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({cmd:c,...x})}).then(r=>r.ok).catch(()=>false);
function crop(f,b){const W=f.displayWidth,H=f.displayHeight,x=Math.round(b.x*W),y=Math.round(b.y*H),w=Math.max(4,Math.round(b.w*W)),h=Math.max(4,Math.round(b.h*H));
 cv.width=w;cv.height=h;cx.drawImage(f,x,y,w,h,0,0,w,h);return cx.getImageData(0,0,w,h)}
function read(f){
 tx.drawImage(f,0,0,32,18);const t=tx.getImageData(0,0,32,18).data;let mx=0;for(let i=0;i<t.length;i+=4)mx=Math.max(mx,t[i],t[i+1],t[i+2]);black=mx<14?black+1:0;
 const o={size:[f.displayWidth,f.displayHeight],crops:[]};if(!boxes||!M)return o;
 for(const k of['home','away','clock']){const b=boxes[k];if(!b)continue;const im=crop(f,b);o.crops.push([k,im]);
  if(k==='clock')o.clock=Recog.readClock(M,im.data,im.width,im.height);else o[k]=Recog.readScore(M,im.data,im.width,im.height)}
 return o}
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
 if(m.boxes!==undefined)boxes=m.boxes;
 if(m.live!==undefined){live=m.live;base=cand=null;ck=[];if(live)cmd('screenStart')}
 if(m.readable){await model;const r=m.readable.getReader();lastAt=performance.now();
  for(;;){const{done,value:f}=await r.read();if(done)break;const now=performance.now();lastAt=now;
   if(now-evalAt>=380){evalAt=now;try{last=read(f);seen++;clock(now)}catch(x){postMessage({error:String(x)})}}f.close()}
  live=false;postMessage({ended:true})}
};
setInterval(()=>{const now=performance.now();judge(now);
 if(!last)return;const st=black>12?'black':now-lastAt>10000?'still':!boxes?'nobox':last.home?.value==null||last.away?.value==null?'lost':'ok';
 postMessage({st,home:last.home,away:last.away,clock:last.clock,size:last.size,crops:last.crops,wait:!!cand,ready:!!base})},400);
