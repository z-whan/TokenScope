/* End-to-end check on a private SQLite sample. No external AI call. */
const fs=require('node:fs'),path=require('node:path'),os=require('node:os');
const {spawn,execFileSync}=require('node:child_process');
const {chromium}=require('playwright-core');
const assert=require('node:assert/strict');
const root=fs.mkdtempSync(path.join(os.tmpdir(),'tokenscope-oc-'));
const db=path.join(root,'.local/share/opencode/opencode.db');
fs.mkdirSync(path.dirname(db),{recursive:true});
const write=(make=false)=>execFileSync('python',['-c',`
import sqlite3,sys,time,json
c=sqlite3.connect(sys.argv[1])
if sys.argv[2]=='1':
 c.execute('CREATE TABLE session_v2 (id TEXT PRIMARY KEY,directory TEXT,parent_id TEXT,fork_session_id TEXT,time_created INTEGER,time_updated INTEGER)')
 c.execute('CREATE TABLE session_message (id TEXT,session_id TEXT,type TEXT,time_created INTEGER,time_updated INTEGER,data TEXT)')
 c.execute("INSERT INTO session_v2 VALUES ('a','/work/alpha',null,null,1,1)")
else:
 t=int(time.time()*1000)
 usage={'model':{'id':'deepseek-v4-pro','providerID':'deepseek'},'tokens':{'input':10000,'output':1000,'reasoning':400,'cache':{'read':100000,'write':0}}}
 c.execute('INSERT INTO session_message VALUES (?,?,?,?,?,?)',('m1','a','assistant',t,t,json.dumps(usage)))
c.commit()
c.close()
`,db,make?'1':'0'],{windowsHide:true});
const delay=ms=>new Promise(r=>setTimeout(r,ms));
async function run(){
 write(true);
 const data=path.join(root,'data');
 for(const name of ['.codex/sessions/empty.jsonl','.claude/projects/example/empty.jsonl','.gemini/antigravity/brain/a/.system_generated/logs/transcript.jsonl']){
  const p=path.join(root,name);fs.mkdirSync(path.dirname(p),{recursive:true});fs.writeFileSync(p,'');
 }
 const child=spawn(path.resolve(process.argv[2]||'TokenScope.exe'),['--headless','--home',root,'--data-dir',data,'--port','0'],{windowsHide:true});
 let b,base,inst;
 try{
  for(let i=0;i<100&&!fs.existsSync(path.join(data,'instance.json'));i++)await delay(100);
  inst=JSON.parse(fs.readFileSync(path.join(data,'instance.json')));
  assert.equal(inst.pid,child.pid);
  base='http://'+inst.address;
  b=await chromium.launch({executablePath:process.env.CHROMIUM_EXE||'C:\\Program Files (x86)\\Microsoft\\Edge\\Application\\msedge.exe',headless:true,args:['--disable-background-networking']});
  const p=await b.newPage({viewport:{width:1280,height:840},colorScheme:'dark'});
  await p.route('**/*',r=>r.request().url().startsWith(base+'/')?r.continue():r.abort());
  await p.goto(base+'/#'+inst.secret);
  await p.getByText('已接入，等待首条用量',{exact:false}).waitFor({timeout:9000});
  assert.equal(await p.locator('.provider').count(),4);
  write();
  await p.locator('.provider.oc .p-num').filter({hasText:'111.4K'}).waitFor({timeout:12000});
  await p.locator('tbody .whale').first().waitFor();
  await p.click('.provider.oc');
  await p.locator('.chip').waitFor();
  const report=await (await fetch(base+'/api/report?range=all&source=OpenCode',{headers:{'X-TokenScope':inst.secret}})).json();
  assert.equal(report.totals.total,111400);
  assert.equal(report.totals.priced,111400);
  assert.equal(report.vendors[0].key,'DeepSeek');
  assert.equal(report.totals.requests,1);
  assert.equal(report.totals.think,400);
  assert.equal(report.totals.read,100000);
  for(let width of [1440,1280,1180,1080,940,780,590,390]){
   await p.setViewportSize({width,height:840});
   assert.equal(await p.evaluate(()=>document.documentElement.scrollWidth),width);
  }
  console.log('PASS SQLite empty, live update, 4 cards, DeepSeek whale, 111400 tokens, model, provider and cost');
 }finally{
  if(b)await b.close();
  if(base)await fetch(base+'/api/exit',{method:'POST',headers:{'Content-Type':'application/json','X-TokenScope':inst.secret},body:'{}'}).catch(()=>{});
  for(let i=0;i<50&&child.exitCode===null;i++)await delay(100);
  if(child.exitCode===null)child.kill();
 }
}
run().catch(e=>{console.error(e);process.exitCode=1}).finally(()=>{
 if(path.dirname(root)===os.tmpdir()&&path.basename(root).startsWith('tokenscope-oc-'))fs.rmSync(root,{recursive:true,force:true})
})
