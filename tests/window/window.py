# A pretend engine around the real window, for the checks beside this file.
import http.server,threading,functools,json,sys,base64,os,glob
ROOT=os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
OUT=os.path.join(ROOT,"dist","window"); os.makedirs(OUT,exist_ok=True)
VERSION=json.load(open(ROOT+"/desktop/wails.json"))["info"]["productVersion"]
from playwright.sync_api import sync_playwright
from PIL import Image
class H(http.server.SimpleHTTPRequestHandler):
    def log_message(s,*a): pass
    def do_GET(s):
        if s.path=="/favicon.ico": s.send_response(204); s.end_headers(); return # browsers ask for it, the app doesn't
        super().do_GET()
    def send_error(s,code,*a,**k): errs.append("%s for %s"%(code,s.path)); super().send_error(code,*a,**k)
srv=http.server.ThreadingHTTPServer(("127.0.0.1",0),functools.partial(H,directory=ROOT+"/desktop/frontend"))
URL='http://127.0.0.1:%d/'%srv.server_address[1]
threading.Thread(target=srv.serve_forever,daemon=True).start()
def pic(a,b):
    im=Image.new("RGB",(112,112)); 
    for y in range(112):
        for x in range(112): im.putpixel((x,y),tuple(int(a[i]+(b[i]-a[i])*y/112) if y<70+10*((x//14)%2) else int(b[i]*.45) for i in range(3)))
    im.save(OUT+"/p.jpg"); return "data:image/jpeg;base64,"+base64.b64encode(open(OUT+"/p.jpg","rb").read()).decode()
P=[pic((90,160,240),(250,200,150)),pic((250,150,90),(120,60,120)),pic((120,200,190),(240,240,210))]
D=[dict(id="a",name="My phone",os="android",kind="phone",online=True),dict(id="b",name="Windows PC",os="windows",kind="desktop",online=True),dict(id="c",name="Office laptop",os="windows",kind="laptop",online=False)]
def mock(devs,lang="en",plat="darwin",learned=False): return """(()=>{const S=%s,P=%s;const ev=window.__ev={},calls=window.__calls=[];window.runtime={EventsOn:(n,f)=>ev[n]=f,OnFileDrop:f=>window.__drop=f};
window.go={main:{App:new Proxy({},{get:(_,f)=>async(...a)=>{if(f!=='State')calls.push([f,...a]);return f==='State'?structuredClone(S):f==='Inspect'?{files:a[0].length,total:24e6,more:false,thumbs:P}:f==='Thumb'?(a[0]==='1'||a[0]==='4'?'':P[a[0]%%3]):f==='PickFiles'?['/x/a.jpg']:f==='CheckUpdate'?window.__upd:f==='Paste'?['/x/Picture 1.png']:f==='SetLook'?(S.chosen=a[0],S.lang=a[0]||'en',S.quiet=a[1],S.learned=a[2],null):null}})}}})()"""%(json.dumps(dict(name="MacBook",folder="/Users/you/Downloads/Wifihole",login=True,menu=False,platform=plat,devices=devs,jobs=[],staged=[],lang=lang,chosen="" if lang=="en" else lang,quiet=False,learned=learned,version=VERSION,lock=False,locked=False,renewed=False)),json.dumps(P))
T=lambda **k:dict(dict(error="",seq=1,count=1,paths=["/x"]),**k)
J=[T(id="4",title="Contract.pdf",dir="in",peer="Windows PC",peerID="b",state="done",done=2400000,total=2400000),
   T(id="2",title="Beach.jpg",dir="in",peer="My phone",peerID="a",state="done",done=5400000,total=5400000),
   T(id="1",title="Holiday video.mp4",dir="out",peer="My phone",peerID="a",state="active",done=910000000,total=1600000000)]
errs=[]; failed=[]
def chk(n,x):
    print("ok  " if x else "FAIL",n)
    if not x: failed.append(n)
plain=lambda t:"".join(c for c in t if c not in "\u2066\u2067\u2068\u2069\u200e\u200f") # without the invisible text-direction marks
def browser():
    """Any Chromium browser that is already installed, with an empty profile. None: Playwright's own."""
    for a in ("Google Chrome","Brave Browser","Vivaldi","Chromium","Microsoft Edge"):
        f="/Applications/%s.app/Contents/MacOS/%s"%(a,a)
        if os.path.exists(f): return f
def end():
    if errs: print("FAIL errors in the window:",errs)
    print("%d problems"%(len(failed)+len(errs))); srv.shutdown(); os._exit(1 if failed or errs else 0)
def run(f):
    with sync_playwright() as p:
        b=p.chromium.launch(executable_path=browser(),timeout=45000); f(b); b.close()
def page(b,devs,js="",dark=False,w=400,h=540,wait=500,rm=True,**k):
    c=b.new_context(viewport=dict(width=w,height=h),device_scale_factor=2,color_scheme="dark" if dark else "light",reduced_motion="reduce" if rm else "no-preference")
    g=c.new_page(); g.on("pageerror",lambda e:errs.append(str(e))); g.on("console",lambda m:m.type=="error" and errs.append(m.text)); g.add_init_script(mock(devs,**k)); g.goto(URL); g.wait_for_timeout(300)
    if js: g.evaluate(js)
    g.wait_for_timeout(wait); return g
jobs="()=>{for(const j of %s)__ev.transfer(j);const j=JSON.parse(%s);j.seq=2;jobs.get('1').rate=34e6;jobs.get('1').mark={t:performance.now(),d:j.done};__ev.transfer(j);for(const t of document.querySelectorAll('.tick'))if(t.closest('.dev').dataset.id==='a')t.remove()}"%(json.dumps(J),json.dumps(json.dumps(J[2])))
def sheet(files,out,cols,g=40):
    ims=[Image.open(f).convert("RGB") for f in files]; w,h=ims[0].size; r=-(-len(ims)//cols)
    s=Image.new("RGB",(cols*w+(cols+1)*g,r*h+(r+1)*g),(120,128,150))
    for i,m in enumerate(ims): s.paste(m,(g+(i%cols)*(w+g),g+(i//cols)*(h+g)))
    s.save(out)
