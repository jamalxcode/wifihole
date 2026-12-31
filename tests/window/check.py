# Uses the window as a person would, with a pretend engine, and draws it into dist/window/.
#   build/build.sh window
import os,sys; sys.path.insert(0,os.path.dirname(os.path.abspath(__file__)))
from window import *

# use
calls=lambda g:g.evaluate("()=>window.__calls.map(c=>JSON.stringify(c)).join(' ')")
def use(b):
    g=page(b,D); g.click('.dev[data-id=a] .go'); g.wait_for_timeout(200); c=calls(g); chk("click sends picked files",'"PickFiles"' in c and '["Send","a",["/x/a.jpg"]]' in c)
    g.click('.dev[data-id=a] .fold'); chk("folder button",'"PickFolder"' in calls(g))
    g.click('.dev[data-id=c] .go'); g.wait_for_timeout(100); chk("away device explains",'Office laptop' in g.inner_text('#notice'))
    for i in range(2): g.click('.dev[data-id=a] .go'); g.wait_for_timeout(150)
    chk("hint goes after 3 sends",g.is_hidden('#hint') and '["SetLook","",false,true]' in calls(g))
    g.keyboard.press("Meta+v"); g.wait_for_timeout(300); chk("paste on Mac stages",g.is_visible('#staged') and 'Picture 1.png' in g.inner_text('#staged'))
    g.click('.dev[data-id=b] .go'); g.wait_for_timeout(200); chk("then sends",'["Send","b",["/x/Picture 1.png"]]' in calls(g) and g.is_hidden('#staged'))
    g.evaluate(jobs); g.wait_for_timeout(100); g.click('#j1 button'); chk("cancel offers undo",g.inner_text('#j1 button')=='Undo' and '"Cancel"' not in calls(g))
    g.click('#j1 button'); chk("undo",g.inner_text('#j1 button')=='Cancel'); g.click('#j1 button'); g.wait_for_timeout(5300); chk("cancels after 5 s",'["Cancel","1"]' in calls(g))
    g.click('#j2 button:has-text("Open")'); g.click('#j2 button:has-text("Show")'); chk("open and show",'["Open","2"]' in calls(g) and '["Show","2"]' in calls(g))
    chk("chime on arrival",'"Chime"' in calls(g))
    g.click('#settings'); g.select_option('#prefLang','ar'); g.wait_for_timeout(300); chk("Arabic at once",g.evaluate("document.dir")=='rtl' and 'الإعدادات' in g.inner_text('#prefsTitle') and 'إلغاء' in g.inner_text('#j1'))
    chk("engine error in Arabic",g.evaluate("E('My phone is short of storage. Free up 2.1 GB there, then retry.')").startswith('المساحة على')); chk("error w/o dot",'ابدأ' in g.evaluate("E('the other device stopped pairing. Start again on both')")); chk("unknown stays",g.evaluate("E('Weird thing of doom.')")=='Weird thing of doom.')
    g.click('#openMine'); g.click('#mine li:first-child button'); g.click('#sureYes'); g.wait_for_timeout(200); chk("remove",'["Remove","a"]' in calls(g)); 
    g=page(b,D[:1]); g.evaluate("()=>{lastDrop={x:5,y:5,at:Date.now()};__drop(0,0,['/q'])}"); g.wait_for_timeout(200); chk("one device: drop anywhere",'["Send","a",["/q"]]' in calls(g))
    g=page(b,D); g.evaluate("()=>{lastDrop={x:5,y:5,at:Date.now()};__drop(0,0,['/q'])}"); g.wait_for_timeout(200); chk("several: drop beside stages",'"Send"' not in calls(g) and g.is_visible('#staged'))
    g=page(b,D[:2],plat="windows"); g.evaluate("""()=>{const d=new DataTransfer();d.items.add(new File([new Uint8Array([137,80,78,71])],'image.png',{type:'image/png'}));window.dispatchEvent(new ClipboardEvent('paste',{clipboardData:d,bubbles:true}))}"""); g.wait_for_timeout(300); chk("Windows screenshot paste",'"PastePicture","iVBORw=="' in calls(g))
    g=page(b,D,"()=>document.querySelector('.go').focus()"); g.keyboard.press("Tab"); 
    L=[page(b,D[:2],jobs,rm=False,wait=1200),page(b,D,jobs,rm=False,wait=1200),page(b,D,jobs,w=340,h=420,rm=False,wait=1200),page(b,D,jobs,w=1200,h=800,rm=False,wait=1200),page(b,D,jobs,lang="ar",wait=300)]
    for i,x in enumerate(L): x.screenshot(path=OUT+f"/w{i}.png")
    many=[dict(D[i%3],id=str(i),name=D[i%3]["name"]+f" {i}") for i in range(9)]; page(b,many,jobs).screenshot(path=OUT+"/w5.png")
run(use)
ims=[Image.open(OUT+f"/w{i}.png").convert("RGB") for i in range(6)]
s=Image.new("RGB",(sum(i.width for i in ims)+140,1640),(120,128,150)); x=20
for i in ims: s.paste(i,(x,20)); x+=i.width+20
s.save(OUT+"/sheet2.png")

# updates
def updates(b):
    g=page(b,D,"()=>document.getElementById('settings').click()"); t=lambda: g.inner_text('#renew'); g.screenshot(path=OUT+"/n0.png")
    chk("shows version",'Version '+VERSION in t() and 'Check for updates' in t()); chk("asks nobody by itself",'CheckUpdate' not in str(g.evaluate("window.__calls")))
    g.evaluate("window.__upd=null"); g.click('#renewDo'); g.wait_for_timeout(150); chk("newest",'is the newest' in t())
    g.evaluate("window.__upd={version:'2.7.0',notes:'Faster on slow Wi-Fi.'}"); g.click('#renewDo'); g.wait_for_timeout(150); chk("found",'2.7.0 is available' in t() and 'Update now' in t()); g.screenshot(path=OUT+"/n1.png")
    g.click('#renewDo'); g.wait_for_timeout(150); chk("installs",'InstallUpdate' in str(g.evaluate("window.__calls")) and 'Restarting' in t())
    g=page(b,D,"()=>{document.getElementById('settings').click();window.go.main.App=new Proxy({},{get:(_,f)=>async()=>{if(f==='CheckUpdate')throw \"couldn't reach GitHub. Check your internet connection\"}})}",lang="ar"); g.click('#renewDo'); g.wait_for_timeout(150); chk("error in Arabic",'تعذّر الوصول' in g.inner_text('#renew')); g.screenshot(path=OUT+"/n2.png")
run(updates); sheet([OUT+f"/n{i}.png" for i in range(3)],OUT+"/sheet5.png",3,24)

# approve
X=D[:2]+[dict(id="z",name="Galaxy Tab",os="android",kind="tablet",online=True,ask=True,by="Windows PC")]
def approve(b):
    g=page(b,X); chk("asks by itself",g.is_visible('#ask') and 'Galaxy Tab' in plain(g.inner_text('#askTitle')) and 'Windows PC' in plain(g.inner_text('#askText'))); chk("not among the devices",g.locator('.dev').count()==2); g.screenshot(path=OUT+"/q0.png")
    g.click('#askYes'); g.wait_for_timeout(100); chk("approve",'"Approve", "z"' in json.dumps(g.evaluate("window.__calls")))
    g=page(b,X); g.click('#ask .later'); g.wait_for_timeout(150); chk("later doesn't nag",not g.is_visible('#ask')); g.click('#settings'); g.click('#openMine'); g.wait_for_timeout(100); g.screenshot(path=OUT+"/q1.png"); chk("listed as not approved",'Not approved. Added by' in plain(g.inner_text('#mine')))
    g=page(b,X); g.click('#askNo'); g.wait_for_timeout(100); chk("remove",'"Remove", "z"' in json.dumps(g.evaluate("window.__calls")))
    g=page(b,X,lang="ar"); g.screenshot(path=OUT+"/q2.png")
run(approve); sheet([OUT+f"/q{i}.png" for i in range(3)],OUT+"/sheet6.png",3,24)

# remove and lock
O=D[:1]+[dict(D[1],ask=True,out=True,by="My phone")]
LOCK="""(()=>{const w=window.go.main.App;window.__ok=false;window.go.main.App=new Proxy({},{get:(_,f)=>async(...a)=>{if(f==='State'){const s=await w.State();return window.__ok?{...s,lock:true}:{lang:s.lang,platform:'darwin',locked:true,lock:true,name:'',devices:[],jobs:[],version:'9.9.9',chosen:''}}if(f==='Unlock'){window.__tries=(window.__tries||0)+1;return window.__ok}return w[f](...a)}})})()"""
def remove_and_lock(b):
    g=page(b,O); chk("asks before removing",'Remove' in plain(g.inner_text('#askTitle')) and 'My phone removed it' in plain(g.inner_text('#askText')) and g.inner_text('#askYes')=='Keep'); g.screenshot(path=OUT+"/l0.png")
    g.click('#askYes'); g.wait_for_timeout(100); chk("keep",'"Approve", "b"' in json.dumps(g.evaluate("window.__calls")))
    c=b.new_context(viewport=dict(width=400,height=540),device_scale_factor=2); g=c.new_page(); g.on("pageerror",lambda e:errs.append(str(e))); g.add_init_script(mock(D)); g.add_init_script(LOCK); g.goto(URL); g.wait_for_timeout(500)
    chk("locked, and asks by itself",g.is_visible('#lock') and g.evaluate("window.__tries")>=1); chk("nothing behind it",g.locator('.dev').count()==0 and g.inner_text('#name')=='Wifihole'); g.screenshot(path=OUT+"/l1.png")
    g.evaluate("window.__ok=true"); g.wait_for_timeout(900); g.click('#lockOpen'); g.wait_for_timeout(300); chk("opens",g.is_hidden('#lock') and g.locator('.dev').count()==3)
    g.click('#settings'); g.wait_for_timeout(200); g.screenshot(path=OUT+"/l2.png"); chk("setting",'Touch ID' in g.inner_text('#prefs') and g.is_checked('#prefLock'))
    g=page(b,O,"()=>{}",lang="ar"); g.screenshot(path=OUT+"/l3.png")
run(remove_and_lock); sheet([OUT+f"/l{i}.png" for i in range(4)],OUT+"/sheet7.png",4,24)

# pictures
def pictures(b):
    W="()=>worm('in')"
    def shot(i,d,js="",anim=False,**k):
        g=page(b,d,js,rm=not anim,wait=0 if anim else 500,**k)
        if anim: g.evaluate(W); g.wait_for_timeout(900)
        g.screenshot(path=OUT+f"/c{i}.png")
    shot(0,D[:2]); shot(1,D[:2],jobs,True); shot(2,D,jobs,True,dark=True); shot(3,D,"()=>{__ev.staged(['/x/a.jpg','/x/b.jpg','/x/c.jpg'])}")
    shot(4,D,"()=>document.getElementById('settings').click()"); shot(5,D,"()=>{document.getElementById('settings').click();setTimeout(()=>document.getElementById('openMine').click(),200)}"); shot(6,D,jobs,True,lang="ar"); shot(7,[])
    shot(8,D,jobs,True,w=340,h=420); shot(9,D,"()=>document.getElementById('settings').click()",w=340,h=420,lang="ar"); shot(10,D[:2],"()=>__ev.pair({stage:'code',peer:'My phone',code:'482913',found:[],error:''})",w=340,h=420); shot(11,D,jobs,True,w=900,h=700)
run(pictures); sheet([OUT+f"/c{i}.png" for i in range(8)],OUT+"/sheet3.png",4,24)
ims=[Image.open(OUT+f"/c{i}.png").convert("RGB") for i in (8,9,10,11)]
s=Image.new("RGB",(sum(i.width for i in ims)+100,1440),(120,128,150)); x=20
for i in ims: s.paste(i,(x,20)); x+=i.width+20
s.save(OUT+"/sheet4.png")

end()
