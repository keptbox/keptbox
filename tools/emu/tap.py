# tt.py LABEL [n]: taps the nth node whose text or description contains LABEL.
import re,subprocess,sys,os
A=os.environ.get('ADB',os.path.expanduser('~/Android/Sdk/platform-tools/adb'))
subprocess.run([A,'shell','uiautomator','dump','/sdcard/ui.xml'],capture_output=True)
x=subprocess.run([A,'shell','cat','/sdcard/ui.xml'],capture_output=True,text=True).stdout
n=int(sys.argv[2]) if len(sys.argv)>2 else 0
hits=[]
for m in re.finditer(r'<node [^>]*>',x):
    s=m.group(0); t=re.search(r'text="([^"]*)"',s).group(1); d=re.search(r'content-desc="([^"]*)"',s).group(1)
    if t.startswith(sys.argv[1]) or d.startswith(sys.argv[1]):
        a,b,c,e=map(int,re.search(r'bounds="\[(\d+),(\d+)\]\[(\d+),(\d+)\]"',s).groups()); hits.append(((a+c)//2,(b+e)//2,t or d))
if len(hits)<=n: print('NOT FOUND',sys.argv[1]); sys.exit(1)
print('tap',hits[n][2][:40].replace('\n',' '),hits[n][:2]); subprocess.run([A,'shell','input','tap',str(hits[n][0]),str(hits[n][1])])
