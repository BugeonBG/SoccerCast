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
function decode(j){const u=b=>{const s=atob(b),a=new Int8Array(s.length);for(let i=0;i<a.length;i++)a[i]=s.charCodeAt(i)<<24>>24;return a};return{w:j.w.map((b,i)=>Float32Array.from(u(b),v=>v*j.s[i])),b:j.b}}
const api={prepare,pick,feature,readScore,readClock,decode,FW,FH};
if(typeof module!=='undefined')module.exports=api;else root.Recog=api;
})(typeof self!=='undefined'?self:globalThis);
