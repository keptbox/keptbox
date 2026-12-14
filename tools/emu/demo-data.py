# Makes a few pictures, two songs, a PDF and a text for the demo server, with nothing but Python.
import zlib,struct,math,os,random
out=os.path.join(os.environ.get('KEPT_WORK',os.path.expanduser('~/.cache/keptbox')),'demo')+'/'
os.makedirs(out+'Photos',exist_ok=True); os.makedirs(out+'Music',exist_ok=True); os.makedirs(out+'Documents',exist_ok=True)
def c(t,d): return struct.pack('>I',len(d))+t+d+struct.pack('>I',zlib.crc32(t+d))
def png(path,w,h,f):
    rows=bytearray()
    for y in range(h):
        rows.append(0)
        for x in range(w): rows+=bytes(f(x/w,y/h))
    open(path,'wb').write(b'\x89PNG\r\n\x1a\n'+c(b'IHDR',struct.pack('>IIBBBBB',w,h,8,2,0,0,0))+c(b'IDAT',zlib.compress(bytes(rows),6))+c(b'IEND',b''))
pal=[((255,140,60),(120,40,140)),((40,120,220),(10,30,80)),((60,190,140),(10,70,80)),((240,90,120),(60,30,110)),((250,200,80),(200,70,50)),((90,200,240),(40,60,160))]
for i in range(12):
    a,b=pal[i%6]; k=2+i%4
    def f(x,y,a=a,b=b,k=k):
        t=min(1,max(0,y+0.18*math.sin(x*k*3.1)))
        m=1 if y>0.62+0.08*math.sin(x*k*2+1) else 0
        col=[int(a[j]*(1-t)+b[j]*t) for j in range(3)]
        return [int(v*0.45) for v in col] if m else col
    png(out+f'Photos/IMG_2026{i+1:02d}.png',480,360,f)
rate=8000; n=rate*20; data=bytes(int(128+60*math.sin(i*2*math.pi*(220+((i//4000)%6)*55)/rate)) for i in range(n))
for name in ['Morning walk','Night drive']:
    open(out+f'Music/{name}.wav','wb').write(b'RIFF'+struct.pack('<I',36+n)+b'WAVEfmt '+struct.pack('<IHHIIHH',16,1,1,rate,rate,1,8)+b'data'+struct.pack('<I',n)+data)
objs=['<< /Type /Catalog /Pages 2 0 R >>','<< /Type /Pages /Count 2 /Kids [3 0 R 5 0 R] >>']
for i in range(2):
    objs.append(f'<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 400] /Contents {4+i*2} 0 R /Resources << /Font << /F1 << /Type /Font /Subtype /Type1 /BaseFont /Helvetica >> >> >> >>')
    t=f'BT /F1 28 Tf 30 300 Td (KeptBox page {i+1}) Tj ET'; objs.append(f'<< /Length {len(t)} >>\nstream\n{t}\nendstream')
s='%PDF-1.4\n'; offs=[]
for i,o in enumerate(objs): offs.append(len(s)); s+=f'{i+1} 0 obj\n{o}\nendobj\n'
x=len(s); s+=f'xref\n0 {len(objs)+1}\n0000000000 65535 f \n'+''.join(f'{o:010d} 00000 n \n' for o in offs)+f'trailer\n<< /Size {len(objs)+1} /Root 1 0 R >>\nstartxref\n{x}\n%%EOF\n'
open(out+'Documents/Report.pdf','wb').write(s.encode('latin1'))
open(out+'Documents/Notes.txt','w').write('KeptBox test notes\n\nThis text opens inside the app.\n')
