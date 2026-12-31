# Finds words on screen that have no Arabic. Needs nothing but Python.
import glob,json,os,re,sys
R=os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
d=json.load(open(R+'/desktop/frontend/words/ar.json'))
j=''.join(open(f).read() for f in glob.glob(R+'/android/app/src/main/java/company/sala/wifihole/*.java') if 'Words.java' not in f)
use=set(re.findall(r'Words\.t\("((?:[^"\\])+)"',j))
for m in re.findall(r'Words\.t\([^;]*?\? *("[^"]+").*?: *("[^"]+")',j): use|={x.strip('"') for x in m}
bad=[u for u in sorted(use) if u not in d and re.search('[A-Za-z]',u)]; left=re.findall(r'(?:setText|text|button|toast)\("([A-Z][^"]+)"',j)
print('missing on the phone:',bad or 'nothing'); print('not translated:',left or 'nothing'); sys.exit(bool(bad))
