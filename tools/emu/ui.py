# What is on the emulator's screen, as text with places: python3 tools/emu/ui.py
# Screens the vault protects come out empty in a screenshot; this still reads them. It waits for the
# screen to be still, so it returns nothing while a video or a spinner runs.
import re,subprocess,os
A=os.environ.get('ADB',os.path.expanduser('~/Android/Sdk/platform-tools/adb'))
subprocess.run([A,'shell','uiautomator','dump','/sdcard/ui.xml'],capture_output=True)
x=subprocess.run([A,'shell','cat','/sdcard/ui.xml'],capture_output=True,text=True).stdout
def get(n,k):
    m=re.search(k+r'="([^"]*)"',n); return m.group(1) if m else ''
for m in re.finditer(r'<node [^>]*>',x):
    n=m.group(0); t,d,b,c=get(n,'text'),get(n,'content-desc'),get(n,'bounds'),get(n,'class').split('.')[-1]
    if t or d or 'Edit' in c: print(c[:10],repr((t or d)[:60]),b)
