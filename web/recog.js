// 점수판 숫자 인식. 브라우저 워커와 Node에서 같은 코드를 쓴다.
(function(root){
const FW=20,FH=28,UP=84;
function upscale(src,w,h,ch,n){ // 한 채널(0,1,2), 밝기(3), 흰 정도(4)를 높이 UP으로 키운다
 const H=UP,W=Math.max(8,Math.round(w*H/h)),o=new Float32Array(W*H);
 const g=(x,y)=>{const i=(y*w+x)*4;return ch<3?src[i+ch]:ch===4?Math.min(src[i],src[i+1],src[i+2]):.299*src[i]+.587*src[i+1]+.114*src[i+2]};
 for(let y=0;y<H;y++){const fy=Math.min(h-1,Math.max(0,(y+.5)*h/H-.5)),y0=Math.floor(fy),y1=Math.min(h-1,y0+1),ty=fy-y0;
  for(let x=0;x<W;x++){const fx=Math.min(w-1,Math.max(0,(x+.5)*w/W-.5)),x0=Math.floor(fx),x1=Math.min(w-1,x0+1),tx=fx-x0;
   o[y*W+x]=(g(x0,y0)*(1-tx)+g(x1,y0)*tx)*(1-ty)+(g(x0,y1)*(1-tx)+g(x1,y1)*tx)*ty}}
 return{d:o,W,H}}
function otsu(d){const h=new Float64Array(256);for(const v of d)h[Math.min(255,Math.max(0,v|0))]++;const N=d.length;let s=0;for(let i=0;i<256;i++)s+=i*h[i];
 let wb=0,sb=0,best=-1,t=0,m0=0,m1=0;for(let i=0;i<255;i++){wb+=h[i];if(!wb)continue;const wf=N-wb;if(!wf)break;sb+=i*h[i];const a=sb/wb,b=(s-sb)/wf,v=wb*wf*(a-b)*(a-b);if(v>best){best=v;t=i+.5;m0=a;m1=b}}
 return{v:best/(N*N),t,m0,m1}}
function comps(d,W,H,t,dark){ // 배경과 반대쪽 화소의 덩어리
 const lab=new Int32Array(W*H),st=new Int32Array(W*H),out=[];let id=0;
 const on=i=>dark?d[i]<t:d[i]>t;
 for(let s=0;s<W*H;s++){if(lab[s]||!on(s))continue;id++;let p=0,x0=W,x1=0,y0=H,y1=0,a=0;st[p++]=s;lab[s]=id;
  while(p){const i=st[--p],x=i%W,y=(i/W)|0;a++;if(x<x0)x0=x;if(x>x1)x1=x;if(y<y0)y0=y;if(y>y1)y1=y;
   for(let dy=-1;dy<=1;dy++)for(let dx=-1;dx<=1;dx++){const X=x+dx,Y=y+dy;if(X<0||Y<0||X>=W||Y>=H)continue;const j=Y*W+X;if(!lab[j]&&on(j)){lab[j]=id;st[p++]=j}}}
  out.push({id,x0,x1,y0,y1,a,w:x1-x0+1,h:y1-y0+1})}
 return{lab,list:out}}
function feature(im,lab,c,o,dark){ // 덩어리 하나를 20x28로 맞춘다
 const f=new Float32Array(FW*FH),{d,W}=im,s=Math.min((FH-4)/c.h,(FW-2)/c.w),tw=c.w*s,th=c.h*s,ox=(FW-tw)/2,oy=(FH-th)/2,lo=dark?o.m1:o.m0,hi=dark?o.m0:o.m1;
 for(let y=0;y<FH;y++)for(let x=0;x<FW;x++){let sum=0;
  for(let q=0;q<4;q++){const sx=c.x0+(x+.25+.5*(q&1)-ox)/s-.5,sy=c.y0+(y+.25+.5*(q>>1)-oy)/s-.5,ix=Math.round(sx),iy=Math.round(sy);
   if(ix<c.x0||iy<c.y0||ix>c.x1||iy>c.y1)continue;const L=lab[iy*W+ix];if(L&&L!==c.id)continue;
   sum+=Math.min(1,Math.max(0,(d[iy*W+ix]-lo)/(hi-lo)))}
  f[y*FW+x]=sum/4}
 return f}
function prepare(px,w,h){
 if(w<5||h<7)return{why:'small'};
 let b=null;for(let ch=0;ch<4;ch++){const im=upscale(px,w,h,ch),o=otsu(im.d);if(!b||o.v>b.o.v*1.02)b={im,o}}
 if(b.o.m1-b.o.m0<32)return{why:'flat'};const im=upscale(px,w,h,4);return{...base(b.im,b.o),white:base(im,otsu(im.d))}}
function base(im,o){const{W,H}=im;
 let up=0,n=0;for(let x=0;x<W;x++){up+=(im.d[x]>o.t)+(im.d[(H-1)*W+x]>o.t);n+=2}for(let y=0;y<H;y++){up+=(im.d[y*W]>o.t)+(im.d[y*W+W-1]>o.t);n+=2}
 const dark=up*2>n,q={im,o,dark,W,H};return cut(q,o.t)}
function cut(q,t){ // t를 넘는 덩어리만 남긴다
 const{W,H}=q,{lab,list}=comps(q.im.d,W,H,t,q.dark);return{...q,lab,list:list.filter(c=>c.x0>0&&c.y0>0&&c.x1<W-1&&c.y1<H-1)}}
// 숫자가 옆의 문양이나 이웃 숫자에 붙어 있으면 한 덩어리가 된다. 기준을 숫자 쪽으로 올려 가며 떼어 보고, 결과가 엇갈리면 버린다
function tries(q){const d=Float32Array.from(q.im.d).sort(),n=d.length,{m0,m1,t}=q.o,bg=q.dark?m1:m0,fg=q.dark?Math.min(m0,d[n*.03|0]):Math.max(m1,d[n*.97|0]),out=[q];
 for(const f of[.6,.7,.8,.88]){const v=bg+(fg-bg)*f;if(q.dark?v<t-4:v>t+4)out.push(cut({...q,o:q.dark?{t:v,m0:fg,m1:2*v-fg}:{t:v,m0:2*v-fg,m1:fg}},v))}
 return q.white&&!q.white.dark&&q.white.o.m1-q.white.o.m0>=32?out.concat(tries(q.white)):out}
function agree(q,read){let v=null,p=0,last=null;for(const x of tries(q)){const r=read(x);if(r.value==null){last??=r;continue}if(v!==null&&v!==r.value)return{value:null,why:'unsure'};v=r.value;p=Math.max(p,r.p||1)}return v===null?last:{value:v,p}}
const softmax=z=>{const m=Math.max(...z),e=z.map(v=>Math.exp(v-m)),s=e.reduce((a,b)=>a+b);return e.map(v=>v/s)};
function classify(M,f){let v=f;for(let l=0;l<M.w.length;l++){const n=M.b[l].length,W=M.w[l],m=v.length,o=new Array(n);for(let j=0;j<n;j++){let s=M.b[l][j];for(let i=0;i<m;i++)s+=v[i]*W[i*n+j];o[j]=l<M.w.length-1?Math.max(0,s):s}v=o}
 const p=softmax(v);let k=0;for(let i=1;i<p.length;i++)if(p[i]>p[k])k=i;return{k,p:p[k]}}
function pick(q){let c=q.list.filter(c=>c.h>=q.H*.3&&c.a>=30&&c.w<c.h*1.25);if(!c.length)return[];const t=c.reduce((a,b)=>b.h>a.h?b:a);
 c=c.filter(x=>x.h>=t.h*.82&&Math.abs(x.y0-t.y0)<t.h*.15).sort((a,b)=>a.x0-b.x0);return c}
// 0~19 사이 점수. 확실하지 않으면 value 가 null
function readScore(M,px,w,h){const q=prepare(px,w,h);if(q.why)return{value:null,why:q.why};return agree(q,x=>score1(M,x))}
function score1(M,q){const c=pick(q);if(!c.length||c.length>2)return{value:null,why:'shape'};
 if(c.length===2&&c[1].x0-c[0].x1>c[0].h*.45)return{value:null,why:'shape'};
 let v=0,p=1;for(const x of c){const r=classify(M,feature(q.im,q.lab,x,q.o,q.dark));if(r.k>9)return{value:null,why:'shape'};v=v*10+r.k;p=Math.min(p,r.p)}
 if(p<.93)return{value:null,why:'unsure',guess:v,p};if(c.length===2&&(v<10||v>19))return{value:null,why:'shape'};return{value:v,p}}
// "23:45" 형태의 시계를 초로
function readClock(M,px,w,h){const q=prepare(px,w,h);return q.why?null:agree(q,x=>({value:clock1(M,x)})).value}
function clock1(M,q){const c=pick(q);if(c.length<3||c.length>5)return null;
 let s='',cut=-1,wide=0;for(let i=0;i<c.length;i++){const r=classify(M,feature(q.im,q.lab,c[i],q.o,q.dark));if(r.k>9||r.p<.9)return null;s+=r.k}
 // 콜론: 마지막 두 자리 앞의 작은 점들
 const a=c[c.length-3],b=c[c.length-2],dots=q.list.filter(d=>d.x0>a.x1-1&&d.x1<b.x0+1&&d.h<a.h*.4&&d.a>4);if(dots.length<2)return null;
 const mm=+s.slice(0,-2),ss=+s.slice(-2);if(ss>59||mm>130)return null;return mm*60+ss}
// ---------- 점수판 통째로 읽기 ----------
// 점수판 전체에서 숫자처럼 생긴 덩어리를 모두 찾아 값을 매긴다. 네모를 숫자에 맞출 필요가 없다
function scale(px,w,h,ch,s){const W=Math.round(w*s),H=Math.round(h*s),o=new Float32Array(W*H),g=new Float32Array(w*h);
 for(let i=0,j=0;i<g.length;i++,j+=4)g[i]=ch===4?Math.min(px[j],px[j+1],px[j+2]):ch===5?Math.max(px[j],px[j+1],px[j+2]):.299*px[j]+.587*px[j+1]+.114*px[j+2];
 const X0=new Int32Array(W),X1=new Int32Array(W),TX=new Float32Array(W);for(let x=0;x<W;x++){const f=Math.min(w-1,Math.max(0,(x+.5)/s-.5));X0[x]=f|0;X1[x]=Math.min(w-1,X0[x]+1);TX[x]=f-X0[x]}
 for(let y=0;y<H;y++){const f=Math.min(h-1,Math.max(0,(y+.5)/s-.5)),y0=(f|0)*w,y1=Math.min(h-1,(f|0)+1)*w,t=f-(f|0);
  for(let x=0;x<W;x++){const a=X0[x],b=X1[x],k=TX[x];o[y*W+x]=(g[y0+a]*(1-k)+g[y0+b]*k)*(1-t)+(g[y1+a]*(1-k)+g[y1+b]*k)*t}}
 return{d:o,W,H}}
// 여러 밝기 기준으로 잘라 본 결과를 자리마다 모은다. lo~hi 는 찾을 숫자 높이(원본 화소)
function glyphs(M,px,w,h,lo,hi){
 const s=Math.min(4,Math.max(1,30/lo)),all=[],D=[];
 for(const[ch,dark]of[[4,false],[3,false],[5,true],[3,true]]){const im=scale(px,w,h,ch,s),{W,H,d}=im,q=Float32Array.from({length:Math.min(4000,d.length)},(_,i)=>d[(i*d.length/Math.min(4000,d.length))|0]).sort(),at=f=>q[Math.min(q.length-1,f*q.length|0)];
  const a=at(.02),b=at(.985);if(b-a<40)continue;
  for(const f of dark?[.25,.36,.48]:[.45,.56,.66,.76,.86]){const t=a+(b-a)*f,{lab,list}=comps(d,W,H,t,dark);
   for(const c of list){if(c.h<lo*s*.12)continue;if(c.h<lo*s||c.h>hi*s||c.a<c.w*c.h*.12){if(c.h<hi*s*.35&&c.w<c.h*2)D.push([(c.x0+c.x1+1)/2/s,(c.y0+c.y1+1)/2/s,c.h/s]);continue}
    if(c.w>c.h*1.15||c.w<c.h*.14||c.x0<1||c.y0<1||c.x1>W-2||c.y1>H-2)continue;
    let fg=0,n=0;for(let y=c.y0;y<=c.y1;y+=2)for(let x=c.x0;x<=c.x1;x+=2)if(lab[y*W+x]===c.id){fg+=d[y*W+x];n++}fg/=n;
    const o=dark?{t,m0:fg,m1:2*t-fg}:{t,m0:2*t-fg,m1:fg},r=classify(M,feature(im,lab,c,o,dark));
    all.push({x0:c.x0/s,x1:(c.x1+1)/s,y0:c.y0/s,y1:(c.y1+1)/s,k:r.k,p:r.p,dark})}}}
 // 같은 자리끼리 묶는다
 const G=[];for(const g of all){const e=G.find(e=>{const ix=Math.min(e.x1,g.x1)-Math.max(e.x0,g.x0),iy=Math.min(e.y1,g.y1)-Math.max(e.y0,g.y0);if(ix<=0||iy<=0)return false;const i=ix*iy;return i/((e.x1-e.x0)*(e.y1-e.y0)+(g.x1-g.x0)*(g.y1-g.y0)-i)>.62});
  if(e)e.v.push(g);else G.push({...g,v:[g]})}
 for(const e of G){const m={};for(const g of e.v)if(g.k<10)m[g.k]=(m[g.k]||0)+Math.max(0,g.p-.5)*2;const r=Object.entries(m).sort((a,b)=>b[1]-a[1]),non=e.v.reduce((a,g)=>a+(g.k>9?g.p:0),0),b=r[0];
  e.k=-1;if(b&&b[1]>=(r[1]?.[1]||0)*2.5&&b[1]>non){const best=e.v.filter(g=>g.k===+b[0]).sort((x,y)=>y.p-x.p)[0];if(best.p>=.9){Object.assign(e,{x0:best.x0,x1:best.x1,y0:best.y0,y1:best.y1,p:best.p});e.k=+b[0];e.n=b[1]}}
  e.w=e.x1-e.x0;e.h=e.y1-e.y0;e.cx=(e.x0+e.x1)/2;e.cy=(e.y0+e.y1)/2}
 return{G,D}}
const near=(a,b)=>Math.abs(a.h-b.h)<Math.max(a.h,b.h)*.13&&Math.abs(a.y0-b.y0)<a.h*.13;
const box=l=>({x0:Math.min(...l.map(g=>g.x0)),x1:Math.max(...l.map(g=>g.x1)),y0:Math.min(...l.map(g=>g.y0)),y1:Math.max(...l.map(g=>g.y1))});
// 한 줄로 이어진 숫자끼리 묶는다. 바로 옆이 글자면 팀 이름의 일부로 보고 뺀다
const colon=(a,b,D)=>D.filter(d=>d[0]>a.x1-a.h*.06&&d[0]<b.x0+a.h*.06&&d[1]>a.y0&&d[1]<a.y1+a.h*.05&&d[2]<a.h*.4).some((d,_,l)=>l.some(e=>Math.abs(e[1]-d[1])>a.h*.22&&Math.abs(e[0]-d[0])<a.h*.12));
function words(G,D=[]){const g=G.filter(e=>e.k>=0).sort((a,b)=>a.x0-b.x0),used=new Set,out=[];
 for(const s of g){if(used.has(s))continue;const l=[s];used.add(s);for(;;){const e=l[l.length-1],n=g.find(x=>!used.has(x)&&near(e,x)&&x.x0>e.cx&&(x.x0-e.x1<e.h*.42||x.x0-e.x1<e.h&&colon(e,x,D)));if(!n)break;l.push(n);used.add(n)}
  const b=box(l),h=b.y1-b.y0,letter=G.some(x=>x.k<0&&x.v.length>1&&near(x,l[0])&&x.w<x.h*1.15&&(Math.abs(x.x0-b.x1)<h*.28||Math.abs(b.x0-x.x1)<h*.28)&&!g.some(y=>y.x0<x.cx&&y.x1>x.cx));
  out.push({l,...b,h,letter,cx:(b.x0+b.x1)/2})}
 return out}
function splitClock(w,D){ // 숫자 3~5개와 그 사이의 콜론
 const n=w.l.length;if(n<3||n>5)return null;const a=w.l[n-3],b=w.l[n-2];if(b.x0-a.x1<w.h*.08||!colon(a,b,D))return null;
 const s=w.l.map(g=>g.k).join(''),m=+s.slice(0,-2),c=+s.slice(-2);return c>59||m>130?null:m*60+c}
const num=l=>l.length===1?l[0].k:l.length===2&&l[0].k===1?10+l[1].k:null;
// '맨시티'의 ㅣ처럼 숫자 1을 닮은 글자 획이면 뒤로 미룬다. 진짜 1보다 가늘고, 왼쪽에 조금 작은 글자 조각이 붙어 있다
const stem=(x,G)=>{const g=x.l[0];if(x.l.length>1||g.k!==1)return 0;const h=g.y1-g.y0,w=g.x1-g.x0;
 return(w<h*.24?.45:0)+(G.some(y=>y.k!==1&&y!==g&&y.x1<=g.x0+h*.06&&g.x0-y.x1<h*.4&&y.y1-y.y0>h*.4&&y.y1-y.y0<h*.93&&y.y0>g.y0-h*.05&&y.y1<g.y1+h*.05)?.45:0)};
// 처음 잡을 때: 점수 두 개와 시계의 자리를 찾는다. 좌표는 0~1
function findBoard(M,px,w,h){
 const{G,D}=glyphs(M,px,w,h,Math.max(7,h*.1),h*.8),W=words(G,D),rel=b=>({x:b.x0/w,y:b.y0/h,w:(b.x1-b.x0)/w,h:(b.y1-b.y0)/h});
 let ck=null;for(const x of W){const v=splitClock(x,D);if(v!=null&&(!ck||x.l.length>ck.x.l.length))ck={v,x}}
 const S=[];for(const x of W){if(ck&&x===ck.x||x.letter)continue;
  if(ck&&x.x0>ck.x.x0-x.h*.2&&x.x1<ck.x.x1+x.h*.2&&x.y0>ck.x.y0-x.h*.3&&x.y1<ck.x.y1+x.h*.3)continue; // 시계의 숫자 일부
  if(ck&&near(x.l[0],ck.x.l[0])&&Math.abs(x.h-ck.x.h)<ck.x.h*.1&&x.x1>ck.x.x0-x.h&&x.x0<ck.x.x1+x.h)continue;
  if(x.l.length<=2&&num(x.l)!=null)S.push(x);
  if(x.l.length===2){const[a,b]=x.l;if(b.x0-a.x1>x.h*.12)S.push(...x.l.map(g=>({l:[g],...box([g]),h:g.h,cx:g.cx,of:x})))}}
 let best=null;for(const a of S)for(const b of S){if(a===b||a.x1>=b.x0||!near(a.l[0],b.l[0]))continue;const gap=(b.x0-a.x1)/a.h;if(gap>5||gap<.1||a.of!==b.of)continue;
  const mid=(a.cx+b.cx)/2,p=Math.min(...a.l.concat(b.l).map(g=>g.p*Math.min(1,g.n/2)));let sc=a.h/h*2+p-gap*.12;if(ck&&Math.abs(ck.x.cx-mid)<a.h*.6)sc+=.8;if(ck&&a.h<ck.x.h*.8)sc-=1;sc-=stem(a,G)+stem(b,G);
  if(!best||sc>best.sc)best={sc,a,b}}
 // 시계가 점수 가운데 아래나 위에 있으면, 한쪽만 찾았을 때 반대쪽 같은 거리에서 다시 찾는다
 if(ck)for(const a of S){if(a.l.length>1||a.h<ck.x.h*1.15||best&&best.a.h>=a.h*.87)continue;const cx=ck.x.cx,d=a.cx-cx;if(Math.abs(d)<a.h*.4||Math.abs(d)>a.h*3)continue;
  const m={x0:cx-d-a.h*.36,x1:cx-d+a.h*.36,y0:a.y0,y1:a.y1};if(m.x0<0||m.x1>w)continue;const q=readNear(M,px,w,h,rel(m),rel(a));if(q.value==null||q.value>9)continue;
  const o={l:[{k:q.value,p:q.p,n:2}],...m,h:a.h,cx:cx-d};best={sc:0,a:d<0?a:o,b:d<0?o:a}}
 if(!best)return null;return{home:rel(best.a),away:rel(best.b),clock:ck?rel(ck.x):null,score:[num(best.a.l),num(best.b.l)],sec:ck?ck.v:null}}
// 잡은 자리 근처에서 같은 높이의 숫자를 찾는다. 1이 2나 10으로 넓어져도 잘리지 않는다
function readNear(M,px,w,h,b,other){const H=b.h*h,cx=(b.x+b.w/2)*w,y=b.y*h,lim=other?Math.abs((other.x+other.w/2)*w-cx)/2:H*1.5;
 const x0=Math.max(0,Math.floor(cx-Math.max(b.w*w/2+H*.95,H*1.05))),x1=Math.min(w,Math.ceil(cx+Math.max(b.w*w/2+H*.95,H*1.05))),y0=Math.max(0,Math.floor(y-H*.3)),y1=Math.min(h,Math.ceil(y+H*1.3));
 const cw=x1-x0,c=new Uint8ClampedArray(cw*(y1-y0)*4);for(let i=y0;i<y1;i++)c.set(px.subarray((i*w+x0)*4,(i*w+x1)*4),(i-y0)*cw*4);
 const{G}=glyphs(M,c,cw,y1-y0,H*.84,H*1.16),W=words(G).filter(q=>Math.abs(q.h-H)<Math.max(2.2,H*.13)&&Math.abs(q.y0+y0-y)<Math.max(2,H*.13));
 let v=null,p=0,at=1e9;for(const q of W){let l=q.l;if(l.length>1&&l[1].x0-l[0].x1>H*.3)l=[l.reduce((a,b)=>Math.abs(a.cx+x0-cx)<Math.abs(b.cx+x0-cx)?a:b)];
  const m=box(l),d=Math.abs((m.x0+m.x1)/2+x0-cx),n=num(l);if(d>Math.min(lim,H*.62)||n==null||d>=at)continue;at=d;v=n;p=Math.min(...l.map(g=>g.p))}
 if(v!==null&&p>=.93)return{value:v,p};
 const k=cutOut(M,c,cw,y1-y0,cx-x0,y-y0,H);return k||{value:null,why:G.length?'unsure':'shape'}}
// 숫자가 옆의 문양이나 글자에 붙어 한 덩어리가 되었을 때: 잉크가 적은 세로줄에서 잘라 가며 읽는다.
// 틀릴 여지가 더 있으므로 weak 로 표시하고, 다른 숫자가 제대로 읽힐 때만 쓴다
function cutOut(M,px,w,h,cx,y,H){const s=Math.min(4,Math.max(1,30/H)),vote={};let top=0;
 for(const[ch,dark]of[[4,false],[3,false],[3,true]]){const im=scale(px,w,h,ch,s),{W,d}=im,Hs=H*s,q=Float32Array.from(d).sort(),a=q[q.length*.03|0],b=q[Math.min(q.length-1,q.length*.98|0)];if(b-a<60)continue;
  const ya=Math.max(0,Math.round((y-H*.08)*s)),yb=Math.min(im.H-1,Math.round((y+H*1.08)*s)),xa=Math.max(1,Math.round(cx*s-Hs*.85)),xb=Math.min(W-2,Math.round(cx*s+Hs*.85));
  for(const f of dark?[.25,.38,.5]:[.5,.62,.74,.86]){const t=a+(b-a)*f,on=i=>dark?d[i]<t:d[i]>t,ink=new Float32Array(W);
   for(let x=xa;x<=xb;x++){let n=0;for(let v=ya;v<=yb;v++)n+=on(v*W+x);ink[x]=n/Hs}
   const cuts=[];for(let x=xa+1;x<xb;x++)if(ink[x]<.42&&ink[x]<=ink[x-1]&&ink[x]<=ink[x+1]&&(ink[x]>0||ink[x-1]>0||ink[x+1]>0))cuts.push(x);
   for(let i=0;i<cuts.length;i++)for(let j=i+1;j<cuts.length;j++){const l=cuts[i],g=cuts[j],wd=g-l-1;if(wd<Hs*.22||wd>Hs*.95||Math.abs((l+g)/2-cx*s)>Hs*.3)continue;
    const cW=wd;let n=0,fg=0;
    // 잘라 낸 칸 안에서 가장 큰 덩어리만
    const sub=new Float32Array(cW*(yb-ya+1));for(let v=ya;v<=yb;v++)for(let x=l+1;x<g;x++)sub[(v-ya)*cW+x-l-1]=d[v*W+x];const cc=comps(sub,cW,yb-ya+1,t,dark),big=cc.list.sort((p,q)=>q.a-p.a)[0];if(!big||big.h<Hs*.9||big.h>Hs*1.1||cc.list[1]&&cc.list[1].a>big.a*.12)continue;
    for(let v=big.y0;v<=big.y1;v+=2)for(let x=big.x0;x<=big.x1;x+=2)if(cc.lab[v*cW+x]===big.id){fg+=sub[v*cW+x];n++}fg/=n;
    const o=dark?{t,m0:fg,m1:2*t-fg}:{t,m0:2*t-fg,m1:fg},r=classify(M,feature({d:sub,W:cW,H:yb-ya+1},cc.lab,big,o,dark));if(r.k<10&&r.p>.9){const u=(r.p-.9)*10*(1-Math.min(.8,ink[l]+ink[g]));vote[r.k]=(vote[r.k]||0)+u;top=Math.max(top,r.p)}}}}
 const e=Object.entries(vote).sort((a,b)=>b[1]-a[1]);if(!e.length||top<.97||e[0][1]<1||e[1]&&e[0][1]<e[1][1]*3)return null;return{value:+e[0][0],p:top,weak:true}}
// 손으로 대충 그린 네모 b(0~1) 안의 숫자에 딱 맞는 네모를 돌려준다
function snap(M,px,w,h,b){const H=b.h*h,x0=Math.max(0,Math.floor(b.x*w-H*.3)),x1=Math.min(w,Math.ceil((b.x+b.w)*w+H*.3)),y0=Math.max(0,Math.floor(b.y*h-H*.1)),y1=Math.min(h,Math.ceil((b.y+b.h)*h+H*.1)),cw=x1-x0,ch=y1-y0;if(cw<5||ch<7)return null;
 const c=sub(px,w,x0,y0,cw,ch),{G,D}=glyphs(M,c,cw,ch,Math.max(6,H*.38),H*1.08),mx=(b.x+b.w/2)*w-x0,my=(b.y+b.h/2)*h-y0;let best=null,bs=0;
 for(const q of words(G,D)){if(num(q.l)==null||Math.abs(q.cx-mx)>b.w*w/2||Math.abs((q.y0+q.y1)/2-my)>H*.3)continue;const v=q.h/H-Math.abs(q.cx-mx)/H*.5;if(v>bs){bs=v;best=q}}
 return best&&{x:(best.x0+x0)/w,y:(best.y0+y0)/h,w:(best.x1-best.x0)/w,h:(best.y1-best.y0)/h}}
// 시계. 자리를 조금 넓게 보고, 안 되면 네모만 잘라 읽는다
function readTime(M,px,w,h,b){const H=b.h*h,cut=(a,c)=>{const x0=Math.max(0,Math.floor(b.x*w-H*a)),x1=Math.min(w,Math.ceil((b.x+b.w)*w+H*a)),y0=Math.max(0,Math.floor(b.y*h-H*c)),y1=Math.min(h,Math.ceil((b.y+b.h)*h+H*c));return[sub(px,w,x0,y0,x1-x0,y1-y0),x1-x0,y1-y0]};
 const[c,cw,ch]=cut(.6,.3),{G,D}=glyphs(M,c,cw,ch,H*.4,H*1.15);let v=null,n=0;for(const q of words(G,D)){const t=splitClock(q,D);if(t!=null&&q.l.length>n){n=q.l.length;v=t}}
 return v??readClock(M,...cut(.12,.12))??readClock(M,...cut(0,0))}
function sub(px,w,x0,y0,cw,ch){const c=new Uint8ClampedArray(cw*ch*4);for(let y=0;y<ch;y++)c.set(px.subarray(((y+y0)*w+x0)*4,((y+y0)*w+x0+cw)*4),y*cw*4);return c}
function decode(j){const u=b=>{const s=atob(b),a=new Int8Array(s.length);for(let i=0;i<a.length;i++)a[i]=s.charCodeAt(i)<<24>>24;return a};return{w:j.w.map((b,i)=>Float32Array.from(u(b),v=>v*j.s[i])),b:j.b}}
const api={snap,readTime,findBoard,readNear,glyphs,words,prepare,pick,feature,readScore,readClock,decode,FW,FH};
if(typeof module!=='undefined')module.exports=api;else root.Recog=api;
})(typeof self!=='undefined'?self:globalThis);
