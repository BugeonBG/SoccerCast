// 유니폼 그림. 방송 화면과 조작판이 같이 쓴다. 색과 무늬만 그린다
const KIT=(()=>{
const BODY='M33 6Q50 17 67 6L76 11Q73 45 76 84Q50 91 24 84Q27 45 24 11Z',SLV='M69 9L91 24Q97 29 95 37L90 49Q82 52 74 45L72 40Z',OUT='M33 6Q50 17 67 6L76 11L91 24Q97 29 95 37L90 49Q82 52 74.500 46Q74 66 76 84Q50 91 24 84Q26 66 25.500 46Q18 52 10 49L5 37Q3 29 9 24L24 11Z';
document.body.insertAdjacentHTML('beforeend',`<svg width="0" height="0" style="position:absolute" aria-hidden="true"><clipPath id="kitB"><path d="${BODY}"/></clipPath><clipPath id="kitS"><path d="${SLV}"/></clipPath></svg>`);
const f=c=>[1,3,5].map(i=>parseInt(c.slice(i,i+2),16)),mix=(a,b,k)=>{const A=f(a),B=f(b);return'#'+A.map((v,i)=>Math.round(v+(B[i]-v)*k).toString(16).padStart(2,'0')).join('')},far=(a,b)=>{const A=f(a),B=f(b);return Math.hypot(...A.map((v,i)=>v-B[i]))},lum=c=>{const[r,g,b]=f(c);return(r*.299+g*.587+b*.114)/255};
const PATS=[['','없음'],['stripes','세로 줄무늬'],['pin','가는 세로줄'],['hoops','가로 줄무늬'],['hpin','가는 가로줄'],['sash','사선 띠'],['half','반반'],['center','가운데 줄'],['band','가슴 띠'],['check','체크'],['zig','지그재그'],['grad','아래로 번지는 색']];
const R=(x,y,w,h,c,o)=>`<rect x="${x}" y="${y}" width="${w}" height="${h}" fill="${c}"${o?` opacity="${o}"`:''}/>`;
function pat(k){const c=k.col2,L=(n,g)=>Array.from({length:n},(_,i)=>g(i)).join('');
 switch(k.pat){
 case'stripes':return R(28.7,0,8.5,92,c)+R(45.75,0,8.5,92,c)+R(62.8,0,8.5,92,c);
 case'pin':return L(9,i=>R(25.4+i*6,0,1.2,92,c,.75));
 case'hoops':return L(4,i=>R(20,17+i*20,60,10,c));
 case'hpin':return L(9,i=>R(20,17+i*8,60,1.5,c,.75));
 case'sash':return`<path d="M20 4L36 0L82 66V84Z" fill="${c}"/><path d="M36 0L41 -1L86 63V71Z" fill="${k.trim}"/>`;
 case'half':return R(50,0,40,92,c);
 case'center':return R(42,0,8,92,c)+R(50,0,8,92,k.trim);
 case'band':return R(20,20,60,13,c);
 case'check':return L(36,i=>(i%6+(i/6|0))%2?R(23+i%6*9,3+(i/6|0)*15,9,15,c):'');
 case'zig':return L(3,i=>`<path d="M20 ${26+i*22}L30 ${18+i*22}L40 ${26+i*22}L50 ${18+i*22}L60 ${26+i*22}L70 ${18+i*22}L80 ${26+i*22}" fill="none" stroke="${c}" stroke-width="2.600" opacity=".85"/>`);
 case'grad':return L(14,i=>R(20,8+i*6,60,6.4,mix(k.body,c,Math.max(0,(i-2)/11))));
 }return''}
// 등번호 테두리. 무늬 위에서도 읽히게 가장 다른 색을 두른다
function edge(k){if(k.pat==='center'&&far(k.num,k.body)>150)return k.body;if(k.pat==='pin'||k.pat==='hpin'||k.pat==='zig')return k.body;if(!k.pat||k.pat==='grad')return far(k.num,k.body)<150?(lum(k.num)>.5?'#16171B':'#FFFFFF'):'';return[k.body,k.col2,'#16171B','#FFFFFF'].map((c,i)=>[c,far(c,k.num)+(i<2?60:0)]).sort((a,b)=>b[1]-a[1])[0][0]}
// kind 는 라인업 모양. flat 은 입체 명암 없음
function svg(k,kind='shirt'){const flat=kind==='white'||kind==='sticker',dark=lum(k.body)<.5,line=mix(k.body,dark?'#FFFFFF':'#1A2036',dark?.42:.5);let back='';
 if(kind==='sticker')back=`<path d="${OUT}" fill="#fff" stroke="#fff" stroke-width="13" stroke-linejoin="round"/>`;
 if(kind==='locker')back='<g fill="none" stroke="#D9DEE8" stroke-width="3.200" stroke-linecap="round" stroke-linejoin="round"><path d="M50 -3V-11Q50 -17 55.500 -17T60 -22"/><path d="M50 -3L68 9M50 -3L32 9"/></g>';
 if(kind==='vivid')back=`<path d="${OUT}" fill="none" stroke="${dark?'#fff':'#1A2036'}" stroke-width="6" stroke-linejoin="round"/>`;
 const same=k.sleeve===k.body,sp=same&&k.pat==='stripes'?`<g clip-path="url(#kitS)"><path d="M80 4L100 20L88 34L72 22Z" fill="${k.col2}" opacity="0"/><path d="M83 10L78 56" stroke="${k.col2}" stroke-width="7.500"/></g>`:same&&k.pat==='hoops'?`<g clip-path="url(#kitS)"><path d="M70 30L100 42" stroke="${k.col2}" stroke-width="8"/></g>`:'';
 const half=`<path d="${SLV}" fill="${k.sleeve}"/>${sp}<path d="M95.500 35L90 49Q82 52 74 45L75.400 40.500Q84 45.500 89.600 43.400L93.400 33.600Z" fill="${k.trim}"/>${flat?'':'<path d="M74 45L72 40L70 20Q78 28 74 45Z" fill="#000" opacity=".12"/>'}`;
 return`<svg class="shirt" viewBox="0 0 100 92">${back}<g>${half}</g><g transform="matrix(-1 0 0 1 100 0)">${half}</g><path d="${BODY}" fill="${k.body}"/>${k.pat?`<g clip-path="url(#kitB)">${pat(k)}</g>`:''}${kind==='sticker'?'<path d="M30 14Q38 22 45 21L38 82Q31 81 27 80Q30 45 28 14Z" fill="#fff" opacity=".22"/>':''}${flat?'':'<path d="M76 11Q73 45 76 84Q70 86.500 63 87.500Q68 50 64 9L67 6Z" fill="#000" opacity=".13"/><path d="M24 11Q27 45 24 84L30 85.700Q32 45 29.500 8Z" fill="#fff" opacity=".1"/>'}<path d="M33 6Q50 17 67 6L64 4.500Q50 9 36 4.500Z" fill="${mix(k.body,'#000000',.45)}"/><path d="M33 6Q50 17.500 67 6" fill="none" stroke="${k.trim}" stroke-width="3.800"/><path d="${OUT}" fill="none" stroke="${line}" stroke-width="${flat?2.2:1.5}" stroke-linejoin="round"/></svg>`}
const plain=c=>{const n=lum(c)>.59?'#16171B':'#FFFFFF';return{body:c,sleeve:c,trim:n,num:n}};
return{svg,edge,plain,PATS,far,lum}})();
