/* UI integration tests. Uses a fresh fake home. No connection to a real peer. */
const {chromium}=require('playwright-core');
const fs=require('node:fs');
const path=require('node:path');
const os=require('node:os');
const {spawn}=require('node:child_process');
const assert=require('node:assert/strict');
const wait=ms=>new Promise(r=>setTimeout(r,ms));
const root=fs.mkdtempSync(path.join(os.tmpdir(),'tokenscope-ui-'));
const data=path.join(root,'data'), home=path.join(root,'user');
const binary=path.resolve(process.argv[2]||'TokenScope.exe');
const stamp=new Date(Date.now()-60000).toISOString();
function seed(name,lines) {
 const file=path.join(home,name);
 fs.mkdirSync(path.dirname(file),{recursive:true});
 fs.writeFileSync(file,lines.map(row=>JSON.stringify(row)).join('\n')+'\n');
 return file;
}
seed('.codex/sessions/2026/12/19/rollout-a.jsonl',[
 {type:'session_meta',payload:{id:'session-one',cwd:'/work/sample'}},
 {type:'turn_context',payload:{model:'gpt-6.3-astra'}},
 ...Array.from({length:31},(_,i)=>({timestamp:new Date(Date.now()-1000*(i+1)).toISOString(),type:'event_msg',payload:{type:'token_count',info:{
   total_token_usage:{input_tokens:1000*(i+1),output_tokens:20*(i+1),total_tokens:1020*(i+1)},
   last_token_usage:{input_tokens:1000,cached_input_tokens:800,output_tokens:20,reasoning_output_tokens:5,total_tokens:1020}}}}))
]);
const claude={timestamp:stamp,sessionId:'s-claude',type:'assistant',message:{id:'msg1',model:'claude-opus-5-6',usage:{input_tokens:800,cache_creation_input_tokens:100,output_tokens:100}}};
seed('.claude/projects/example/chat.jsonl',[claude,claude]);
seed('.gemini/antigravity/brain/v1/.system_generated/logs/transcript.jsonl',[{created_at:stamp,step_index:1,type:'PLANNER_RESPONSE',model:'gemini-4-neon-medium',input_tokens:900,cache_read_tokens:500,output_tokens:100}]);
const total=31*1020+1000+1500;
let child,inst,browser,page,base;
let errors=[];
async function until(test,limit=11000){
 const stop=Date.now()+limit;
 while(!await test()){if(Date.now()>stop)throw Error('timeout checking '+String(test).slice(0,130)); await wait(120)}
}
async function api(route,body){
 const r=await fetch(base+'/api/'+route,{signal:AbortSignal.timeout(8000),method:body?'POST':'GET',headers:{'X-TokenScope':inst.secret,'Content-Type':'application/json'},body:body?JSON.stringify(body):undefined});
 assert.equal(r.status,200);return r.json();
}
async function launch(){
 child=spawn(binary,['--headless','--port','0','--data-dir',data,'--home',home],{windowsHide:true,stdio:'ignore'});
 await until(()=>{try{inst=JSON.parse(fs.readFileSync(path.join(data,'instance.json')));return inst.pid===child.pid}catch{return false}});
 base='http://'+inst.address;
 await until(async()=>{const x=await api('status');return !x.scan.busy && x.scan.last>0});
}
async function stop(){
 if(!child||child.exitCode!==null)return;
 try{await api('exit',{});await until(()=>child.exitCode!==null,5000)}
 catch{child.kill()}
}
const click=async(act,v)=>{
 const surface=await page.locator('dialog[open]').count()?page.locator('dialog[open]'):page;
 await surface.locator('[data-action="'+act+'"]'+(v!==undefined?'[data-value="'+v+'"]':'')).first().click();
};
const read=async(sel)=>page.locator(sel).first().textContent();
const textIs=async(sel,part)=>until(async()=>((await read(sel))||'').includes(part));
const dismiss=()=>click('dismiss');
async function test(){
 await launch();
 const exe=process.env.CHROMIUM_EXE||'C:\\Program Files (x86)\\Microsoft\\Edge\\Application\\msedge.exe';
 browser=await chromium.launch({executablePath:exe,headless:true,args:['--disable-background-networking','--disable-extensions']});
 page=await browser.newPage({locale:'zh-CN',viewport:{width:1220,height:820},colorScheme:'light'});
 page.setDefaultTimeout(4500);
 page.on('pageerror',e=>errors.push(e.message));
 page.on('console',m=>{if(m.type()==='error')errors.push(m.text().slice(0,100))});
 await page.route('**/*',r=>r.request().url().startsWith(base+'/')?r.continue():r.abort());
 await page.goto(base+'/#'+inst.secret);
 await page.waitForSelector('.kpinum');
 await click('nav','quota');
 await page.waitForSelector('.limit-card');
 assert.equal(await page.locator('.limit-card').count(),3);
 await click('nav','overview');
 await page.waitForSelector('.kpinum');
 assert.equal(await page.locator('.provider').count(),3);
 assert.deepEqual(await page.locator('.provider .sprite').evaluateAll(nodes=>nodes.map(n=>n.getAttribute('aria-label'))),['Codex 小机器人','Clawd 小螃蟹','Gemini 星星']);
 assert.equal((await api('report?range=7d')).totals.total,total);
 await click('app','Claude Code');
 await page.waitForSelector('.chip');
 await textIs('.kpi .kpinum','1K');
 await textIs('.provider.codex .p-num','31.62K');
 await textIs('.provider.gemini .p-num','1.5K');
 await click('clear','source');
 await textIs('.kpi .kpinum','34.12K');
 await click('ring','fresh');
 await textIs('.ring span','不含缓存读');
 await click('chart','usd');await textIs('.legend','USD');
 await click('chart','fresh');await textIs('.legend','已排除缓存读取');
 await click('chart','total');await click('period','today');
 await page.waitForSelector('.period .on[data-value=today]');
 await page.locator('.bar-spot:not(.zero)').last().click();
 await page.waitForSelector('.history');
 await click('clear','hour');
 await page.waitForSelector('.history');
 await textIs('.history h2','33');
 await click('page','2');await textIs('.pagination','2 / 2');
 await click('detail','0');await textIs('#dialog','请求详情');await dismiss();
 await page.fill('#search input','OPUS');
 await page.press('#search input','Enter');await textIs('.history h2','1 次请求');
 await click('clear','q');await textIs('.history h2','33');
 await click('export');await textIs('#dialog','CSV 已导出');
 const csvPath=await read('#dialog .explain');
 assert.equal(fs.readFileSync(csvPath,'utf8').trim().split('\n').length,34);await dismiss();
 console.log('PASS charts, hourly drilldown, details, history search, paging and CSV');
 await click('nav','analytics');await page.waitForSelector('.heat');
 await click('group','vendors');await textIs('tbody','Anthropic');
 await click('group','projects');await textIs('tbody','sample');
 await click('group','periods');await page.waitForSelector('tbody [data-action=point]');
 await textIs('thead','小时');
 await click('period','7d');await textIs('thead','日期');
 await page.locator('tbody [data-action=point]').first().click();
 await textIs('thead','小时');
 await page.locator('tbody [data-action=point]').first().click();
 await page.waitForSelector('.history');
 await click('clear','hour');await textIs('.history h2','33');
 await click('period','today');await click('nav','analytics');
 await click('group','models');
 await click('filters');await page.selectOption('#filters select[name="source"]','Codex');await page.click('#filters button[type=submit]');await textIs('.kpinum','31');
 await click('clear','source');
 await click('date');await click('period','month');
 await page.waitForSelector('.datebtn.on');
 await click('period','all');
 await click('nav','settings');
 await page.waitForSelector('#seconds');
 await click('theme','dark');assert.equal(await page.locator('html').getAttribute('data-theme'),'dark');
 await click('units','cn');await click('prices');await page.waitForSelector('#dialog .price-name');
 await page.locator('[data-action=rate][data-value="gpt-6.3-astra"]').first().click();
 for(const n of ['input','read','long','write','output'])await page.fill('#priceform [name='+n+']','2');
 await page.click('#priceform [type=submit]');
 await textIs('#dialog','自定');
 const priced=await api('report?range=all&source=Codex');
 assert(Math.abs(priced.totals.usd-.06324)<1e-8);
 await page.locator('[data-action=rate][data-value="gpt-6.3-astra"]').first().click();
 await click('rate-reset');await page.waitForSelector('#dialog .price-name');await dismiss();
 assert.notEqual((await api('report?range=all&source=Codex')).totals.usd,priced.totals.usd);
 await click('nav','devices');await click('rename');
 await page.fill('#renameform [name=name]','Desk');
 await page.click('#renameform [type=submit]');
 await textIs('.my-device','Desk');
 await click('invite');await textIs('#dialog','开启 Tailscale 同步');await dismiss();
 assert.equal((await api('status')).net.active,false);
 console.log('PASS vendor, project and app filters, pricing override/reset, preferences and offline devices');
 await click('nav','overview');await page.waitForSelector('.kpinum');
 await click('live');await until(async()=>!(await api('status')).settings.live);
 const input=path.join(data,'imports','export.jsonl');
 const sample={timestamp:new Date().toISOString(),model:'test-unknown',id:'unique-1',usage:{input_tokens:15120,output_tokens:760}};
 fs.writeFileSync(input,JSON.stringify(sample)+'\n');
 await wait(2500);
 assert.equal((await api('report?range=all')).totals.total,total);
 await click('live');await until(async()=>(await api('report?range=all')).totals.total===50000);
 await textIs('.kpi .kpinum','5万');
 const line=JSON.stringify({...sample,id:'unique-2',usage:{input_tokens:8800,output_tokens:1200}});
 fs.appendFileSync(input,line.slice(0,25));
 await wait(2500);assert.equal((await api('report?range=all')).totals.total,50000);
 fs.appendFileSync(input,line.slice(25)+'\n'+line+'\n');
 await textIs('.kpi .kpinum','6万');
 assert.equal((await api('report?range=all')).totals.total,60000);
 await click('live');await until(async()=>!(await api('status')).settings.live);
 await click('refresh');await wait(500);
 assert.equal((await api('report?range=all')).totals.total,60000);
 console.log('PASS pause/resume, live tail, half-written JSON, dedup and manual refresh');
 for(const w of [1440,1130,940,800,710,590,390]){
  await page.setViewportSize({width:w,height:810});await wait(90);
  const state=await page.evaluate(()=>({width:document.documentElement.scrollWidth,overflow:[...document.querySelectorAll('.panel,.metrics,.providers,.provider,.parts,.toolbar,.ring,.nav,.kpi,.heading')].filter(n=>n.scrollWidth>n.clientWidth+3).map(n=>n.className)}));
  assert.equal(state.width,w,'window overflow '+w);
  assert.deepEqual(state.overflow,[],w+' overflow: '+JSON.stringify(state.overflow));
 }
 assert.deepEqual(errors,[]);
 await browser.close();browser=null;await stop();
 await launch();
 const recovered=await api('report?range=all');
 assert.equal(recovered.totals.total,60000);
 assert.equal((await api('status')).settings.live,false);
 console.log('PASS seven window sizes and restart');
}
test().catch(e=>{console.error(e.stack,errors);process.exitCode=1}).finally(async()=>{
 if(browser)await browser.close();
 await stop();
 // Remove only the temporary fixture this process created.
 if(path.dirname(root)===os.tmpdir()&&path.basename(root).startsWith('tokenscope-ui-'))fs.rmSync(root,{recursive:true,force:true});
});
