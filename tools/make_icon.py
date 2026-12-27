import struct,io,sys
from PIL import Image,ImageDraw
def pic(n):
    k=8;N=n*k;im=Image.new('RGBA',(N,N));d=ImageDraw.Draw(im);u=N/64
    d.rounded_rectangle((0,0,N-1,N-1),12*u,fill='#1A2036');d.polygon([(18*u,10*u),(34*u,10*u),(24*u,54*u),(8*u,54*u)],fill='#0F86AC');d.polygon([(40*u,10*u),(56*u,10*u),(46*u,54*u),(30*u,54*u)],fill='#E4572E')
    return im.resize((n,n),Image.LANCZOS)
ic=[]
for n in(16,24,32,48,64,256):
    b=io.BytesIO();pic(n).save(b,'PNG');ic.append((n,b.getvalue()))
ver=(1,0,0,0);L=lambda s:s.encode('utf-16le')+b'\0\0'
def pad(b):return b+b'\0'*(-len(b)%4)
def blk(key,val,typ,kids=b'',vl=None):
    h=pad(struct.pack('<HHH',0,len(val) if vl is None else vl,typ)+L(key));body=h+val
    if kids:body=pad(body)+kids
    return struct.pack('<H',len(body))+body[2:]
S=lambda k,v:pad(blk(k,L(v),1,vl=len(v)+1))
ffi=struct.pack('<13I',0xFEEF04BD,0x10000,ver[0]<<16|ver[1],ver[2]<<16|ver[3],ver[0]<<16|ver[1],ver[2]<<16|ver[3],0x3f,0,0x40004,1,0,0,0)
st=b''.join(S(k,v) for k,v in dict(CompanyName='SoccerCast',FileDescription='SoccerCast 축구 입중계',FileVersion='1.0.0.0',InternalName='SoccerCast',LegalCopyright='본 프로그램의 모든 권한은 제작자인 아누에게 있습니다. 사용 허가는 디스코드로 문의 바랍니다.',OriginalFilename='SoccerCast.exe',ProductName='SoccerCast',ProductVersion='1.0.0.0').items())
vi=blk('VS_VERSION_INFO',ffi,0,pad(blk('StringFileInfo',b'',1,pad(blk('041204B0',b'',1,st))))+pad(blk('VarFileInfo',b'',1,pad(blk('Translation',struct.pack('<HH',0x412,1200),0)))))
man=b'''<?xml version="1.0" encoding="UTF-8" standalone="yes"?><assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0"><assemblyIdentity type="win32" name="SoccerCast" version="1.0.0.0" processorArchitecture="amd64"/><trustInfo xmlns="urn:schemas-microsoft-com:asm.v3"><security><requestedPrivileges><requestedExecutionLevel level="asInvoker" uiAccess="false"/></requestedPrivileges></security></trustInfo><compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1"><application><supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/></application></compatibility><application xmlns="urn:schemas-microsoft-com:asm.v3"><windowsSettings><dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2</dpiAwareness></windowsSettings></application></assembly>'''
grp=struct.pack('<HHH',0,1,len(ic))+b''.join(struct.pack('<BBBBHHIH',n%256,n%256,0,0,1,32,len(b),i+1) for i,(n,b) in enumerate(ic))
res={3:{i+1:b for i,(n,b) in enumerate(ic)},14:{1:grp},16:{1:vi},24:{1:man}}
nl=sum(len(v) for v in res.values());rt=16+8*len(res);l2=sum(16+8*len(v) for v in res.values());off2=rt;off3=rt+l2;offe=off3+24*nl;offd=offe+16*nl
D=lambda n:struct.pack('<IIHHHH',0,0,0,0,0,n)
root=D(len(res));t2=t3=te=dt=b'';rel=[]
for ty,items in sorted(res.items()):
    root+=struct.pack('<II',ty,0x80000000|(off2+len(t2)));t2+=D(len(items))
    for i,b in sorted(items.items()):
        t2+=struct.pack('<II',i,0x80000000|(off3+len(t3)));t3+=D(1)+struct.pack('<II',0x412,offe+len(te));rel.append(offe+len(te));te+=struct.pack('<IIII',offd+len(dt),len(b),0,0);dt+=b+b'\0'*(-len(b)%8)
sec=root+t2+t3+te+dt
o=struct.pack('<HHIIIHH',0x8664,1,0,60+len(sec)+10*len(rel),1,0,0)
o+=struct.pack('<8sIIIIIIHHI',b'.rsrc',0,0,len(sec),60,60+len(sec),0,len(rel),0,0x40000040)+sec+b''.join(struct.pack('<IIH',r,0,3) for r in rel)
o+=struct.pack('<8sIhHBB',b'.rsrc',0,1,0,3,0)+struct.pack('<I',4)
open(sys.argv[1],'wb').write(o)
