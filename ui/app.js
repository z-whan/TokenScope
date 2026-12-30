'use strict';
const key=location.hash.slice(1)||sessionStorage.getItem('session')||'';
if(location.hash){sessionStorage.setItem('session',key);history.replaceState(null,'',location.pathname)}
const ranges=['today','yesterday','24h','7d','30d','month','week','year','all'];
const lastRange=localStorage.getItem('range');
const state={
 page:'overview',q:{range:ranges.includes(lastRange)?lastRange:'7d'},number:1,chart:'total',ring:'token',group:'models',sort:'total',
 theme:localStorage.getItem('theme')||'system',units:localStorage.getItem('units')||'auto',
 status:null,report:null,prices:null,modal:null,invite:null,quit:false,
 busy:0,fetchId:0,polling:false,seenVersion:0,lastData:0,viewTag:'',syncRequested:0
};
document.documentElement.dataset.theme=state.theme;
document.documentElement.dataset.units=state.units;
let toastTimer=0;
function toast(message,long=false){
 const el=$('#toast');el.textContent=message;el.hidden=false;
 clearTimeout(toastTimer);toastTimer=setTimeout(()=>el.hidden=true,long?7000:2900)
}
async function api(name,data){
 const init={headers:{'X-TokenScope':key}};
 if(data!==undefined){init.method='POST';init.headers['Content-Type']='application/json';init.body=JSON.stringify(data)}
 const r=await fetch('/api/'+name,init);
 let val;
 try{val=await r.json()}catch{throw new Error('本地服务响应异常')}
 if(!r.ok)throw new Error(val.error||'请求失败');
 return val;
}
function params(){
 const p=new URLSearchParams();
 for(const [k,v] of Object.entries(state.q))if(v)p.set(k,v);
 p.set('page',state.number);p.set('size',25);return p.toString()
}
function updateClock(){
 const s=state.status;
 if(!s)return;
 const scan=s.scan;
 const w=$('#updated');
 if(w)w.textContent=scan.busy||s.rebuilding?'正在建立索引':scan.last?((s.settings.live?'更新于 ':'暂停于 ')+clock(scan.last)):'首次扫描中';
 $('#live').setAttribute('aria-checked',String(s.settings.live));
 $('#live').title=s.settings.live?'正每 '+s.settings.seconds+' 秒检查活跃日志，点击暂停':'点击开始实时更新';
 $('#refresh').classList.toggle('spin',!!scan.busy||!!state.syncRequested);
 const banner=$('#alert');
 let message='';
 if(s.rebuilding || (scan.busy && scan.total>=8)) {
   const prog=scan.total?Math.round(scan.done/scan.total*100):0;
   message=`<div class="banner">${icon('refresh',16)}<span>${s.rebuilding?'正在重建本机索引':'正在读取本机历史 · '+scan.done+' / '+scan.total+' 个文件，已完成 '+prog+'%'}</span>${s.rebuilding?'':progress(prog)}</div>`
 }else if(scan.warning){message=`<div class="banner warning">${esc(scan.warning)}${rowLink('nav','settings','查看来源')}</div>`}
 else if(['overview','analytics','history'].includes(state.page)) {
    const stale=s.net.peers.filter(p=>p.last&&(!s.net.active||p.error||!s.settings.live)&&(!state.q.device||state.q.device===p.id));
    if(stale.length)message=`<div class="banner warning">${icon('clock',16)}<span>含 ${stale.length} 台设备的缓存，最近同步于 ${dateTime(Math.max(...stale.map(p=>p.last)))}</span>${rowLink('nav','devices','查看状态')}</div>`;
 }
 if(banner.innerHTML!==message)banner.innerHTML=message;
}
function render(){
 if(!state.status)return;
 const p=state.page, r=state.report;
 $$('#menu button,#settings').forEach(el=>{if(el.dataset.value===p)el.setAttribute('aria-current','page');else el.removeAttribute('aria-current')});
 header();
 hideTip();
 if(p==='settings')$('#view').innerHTML=settings();
 else if(p==='quota'){
   const expanded=new Set($$('.limit-row details[open]').map(el=>el.dataset.group));
   $('#view').innerHTML=quotaPage();
   $$('.limit-row details').forEach(el=>el.open=expanded.has(el.dataset.group));
 }
 else if(p==='devices')$('#view').innerHTML=devices();
 else if(r)$('#view').innerHTML=(p==='overview'?overview(r):p==='analytics'?analytics(r):historyView(r))+
   `<div class="foot"><span>${esc(r.zone)} · ${r.duplicates?'已合并 '+raw(r.duplicates)+' 条跨设备重复记录':'按本机时区统计'}</span><button data-action="prices">API 费用为估算值，查看计价规则 ${icon('next',13)}</button></div>`;
 state.viewTag=tagFor(state.status);
}
function tagFor(s){
 return JSON.stringify([s.settings,s.hotkeyActive,s.net,s.scan.sources,s.scan.warning,s.rebuilding,s.message,s.claudeHook,s.claudeNote,s.allowances,Math.floor(s.now/60000)]);
}
async function getData(scroll=false){
 if(!state.status)return;
 const id=++state.fetchId;
 if(!['devices','settings','quota'].includes(state.page)) {
    const r=await api('report?'+params());
    if(id!==state.fetchId)return;
    state.report=r;state.seenVersion=r.version;state.lastData=Date.now();
 }
 render();
 if(scroll)window.scrollTo({top:0,behavior:'instant'});
}
function softError(e){
 if(state.quit)return;
 const msg=(e.message||'').match(/fetch|Network|load failed/i)?'无法连接本机服务，请从托盘重新打开面板':e.message||'无法处理请求';
 if($('#dialog').open) {
    const t=$('#dialog .dialog-error');if(t){t.textContent=msg;t.hidden=false;return}
 }
 toast(msg,true);
}
async function poll(force=false){
 if(state.quit||state.polling&&!force)return;
 if(!force && document.hidden)return;
 state.polling=true;
 try {
    const s=await api('status'),last=state.status;
    if(s.message && s.message!==last?.message)toast(s.message);
    state.status=s;
    if(state.syncRequested&&(s.scan.last>state.syncRequested||Date.now()-state.syncRequested>8000)){
        state.syncRequested=0;if(!s.scan.busy)toast('用量已刷新');
    }
    if(state.q.device && !s.labels[state.q.device])delete state.q.device;
    updateClock();
    if($('#dialog').open&&!force || !force && document.activeElement?.matches('input,textarea,select'))return;
    const pageMeta=['settings','devices','quota'].includes(state.page);
    const aged=Date.now()-state.lastData>30000&&s.settings.live;
    const newDay=state.report && isoDate(state.report.now)!==isoDate(s.now);
    if(force || !last || (pageMeta?state.viewTag!==tagFor(s):s.version!==state.seenVersion||aged||newDay||JSON.stringify(last.labels)!==JSON.stringify(s.labels)))await getData();
 } catch(e){
    if(!state.report && !state.quit)$('#view').innerHTML=empty('本地面板暂时不可用','请从托盘重新打开 TokenScope');
    if(!state.quit){$('#alert').innerHTML='<div class="banner warning">连接已中断，请从托盘或菜单栏重新打开面板。</div>';if(force)softError(e)}
 } finally {state.polling=false}
}
async function tick(){
 await poll();
 if(!state.quit)setTimeout(tick,document.hidden?6000:(state.status?.scan.busy?500:state.status?.settings.live?1350:3000))
}
function dialog(name,body,wide=false){
 const d=$('#dialog');state.modal=name;
 d.className=wide?'wide':'';
 d.innerHTML=`<div class="modal-head"><h2 id="dialog-title">${esc(name)}</h2><button data-action="dismiss" class="iconbtn" aria-label="关闭">${icon('close',20)}</button></div><div class="modal-body"><p class="dialog-error" hidden></p>${body}</div>`;
 if(!d.open)d.showModal();
 d.scrollTop=0;hideTip()
}
function dismiss(){
 if($('#dialog').open)$('#dialog').close();state.modal=null;
}
function ask(label,content,action,value='',confirm='确定'){
 dialog(label,`<p class="explain">${esc(content)}</p><div class="dialog-actions">${btn('dismiss','取消')}${btn(action,confirm,value,'primary')}</div>`)
}
function filterDialog(){
 const r=state.report;
 if(!r)return;
 const controls=['source','vendor','model','kind','project'].map(k=>`<label>${filters[k]}<select name="${k}" class="control">${opt('','全部'+filters[k],state.q[k])}${r.options[k].map(o=>opt(o,o,state.q[k])).join('')}</select></label>`).join('');
 dialog('筛选用量',`<form class="form" id="filters">${controls}
 <label>搜索<input class="control" name="q" maxlength="90" placeholder="模型、项目、会话" value="${esc(state.q.q||'')}"></label>
 <div class="dialog-actions">${btn('reset','清空筛选','','plain')}<button type="submit" class="btn primary">应用筛选</button></div></form>`)
}
function dates(){
 const q=state.q,t=new Date();
 dialog('选择日期',`<div class="options">${['yesterday','24h','week','month','year','all'].map(k=>btn('period',periods[k],k,k===q.range?'highlight':'')).join('')}</div><form id="dateform" class="form">
 <div class="two"><label>开始日期<input class="control" required type="date" name="from" min="2015-01-01" max="${isoDate(t)}" value="${esc(q.from||state.report.start)}"></label>
 <label>结束日期<input required type="date" class="control" name="to" min="2015-01-01" max="${isoDate(t)}" value="${esc(q.to||isoDate(t))}"></label></div>
 <div class="dialog-actions"><button class="btn primary" type="submit">应用日期</button></div></form>`)
}
async function prices(){
 const p=state.prices=await api('prices');
 const names=Object.keys(p.models).sort();
 const rows=(pairs)=>pairs.map(([k,r])=>`<tr><td class="price-name"><span>${esc(k)}</span>${r.manual?tag('自定'):(r.model?'':tag('未计价','#eb865d'))}</td>
 ${['input','read','write','long','output'].map(n=>`<td>${r.model?r[n]:'—'}</td>`).join('')}
 <td>${btn('rate',r.model?'编辑':'填价',k,'small')}</td></tr>`).join('');
 const head='<thead><tr><th>模型</th><th>输入</th><th>缓存读</th><th>短写</th><th>长写</th><th>输出</th><th></th></tr></thead>';
 const active=names.map(n=>[n,p.models[n]]);
 dialog('模型单价 · USD / 百万 tokens',`<div class="prose"><p>公开标准文本 API 价格快照 · ${esc(p.date)}。仅作等价消耗参考，不代表订阅或账户实际扣款。— 表示未计价，并非免费。</p>
 <p>OpenCode 的 DeepSeek -free 免费渠道也显示官方 API 等值，不代表实付。DeepSeek 表中列出低谷价。周一至周五 UTC 01:00–04:00、06:00–10:00 按两倍计价，周末和已收录的中国节假日（2026–2027）除外。按记录时间逐次估算，第三方网关实际费率可能不同。</p>
 <p>支持长上下文分档的 GPT 模型在单次总输入超过 272,000 后，输入及缓存费率 ×2，输出 ×1.5。Haiku 5.5 超过 100,000 时各项 ×5。短写 / 长写分别对应 Claude 的 5 分钟 / 1 小时、GPT 的 30 分钟 / 12 小时。未记录时长按短写估算。</p></div>
 <h3 class="spaced">日志内出现的模型</h3><div class="table-cover"><table>${head}<tbody>${rows(active)}</tbody></table></div>
 <details><summary>完整价格表（${p.rates.length}）</summary><div class="table-cover"><table>${head}<tbody>${rows(p.rates.map(r=>[r.model,r]))}</tbody></table></div></details>
 <div class="prose"><p>价格来源可复制到浏览器核对。程序本身不联网取价。</p>
 ${[...new Set(p.rates.map(r=>r.link).filter(Boolean))].map(u=>`<code class="source-url">${esc(u)}</code>`).join('')}</div>`,true);
}
function rateDialog(name){
 const p=state.prices,r=p.models[name]||p.rates.find(r=>r.model===name)||{};
 dialog('编辑本机估价',`<form id="priceform" class="form"><h3 class="wrapany">${esc(name)}</h3><input type="hidden" name="model" value="${esc(name)}">
 <p>每百万 tokens 的美元单价。自定价是固定值，会覆盖本机标准价和长上下文分档。</p>
 <div class="two">${Object.entries({input:'普通输入',read:'缓存读取',write:'短时写入',long:'长时写入',output:'输出（含推理）'}).map(([k,v])=>`<label>${v}<input required name="${k}" type="number" class="control" step="any" min="0" max="1000000" value="${r.model?r[k]:''}"></label>`).join('')}</div>
 <div class="dialog-actions">${btn('prices','返回') }${r.manual?btn('rate-reset','恢复默认',name,'plain'):''}<button type="submit" class="btn primary">保存</button></div></form>`);
}
async function preference(change){
 await api('preferences',{...state.status.settings,...change});await poll(true)
}
async function navigate(page){
 state.page=page;
 if(page!=='history')state.number=1;
 await getData(true)
}
async function updateFilter(changes,scroll=true){
 Object.assign(state.q,changes);state.number=1;dismiss();await getData(scroll)
}
function showTip(el,e){
 const t=$('#tooltip');
 if(el.dataset.point!==undefined){
  const row=state.report?.series[+el.dataset.point];if(!row)return;t.innerHTML=pointTip(row)
 }else t.textContent=el.dataset.tip;
 t.hidden=false;
 const b=el.getBoundingClientRect(),x=e.clientX||b.left+b.width/2,y=e.clientY||b.top;
 const w=t.offsetWidth,h=t.offsetHeight;
 t.style.left=Math.max(8,Math.min(x+14,innerWidth-w-9))+'px';
 t.style.top=Math.max(8,Math.min(y+14+h<innerHeight?y+14:y-h-10,innerHeight-h-8))+'px'
}
function hideTip(){$('#tooltip').hidden=true}
function importGuide(){
 dialog('导入其他应用的用量',`<div class="prose"><p>把 UTF-8 编码的 .jsonl 文件放入导入目录，每行一条请求，仅需时间、模型、唯一请求编号及用量。支持 OpenAI 和 Claude API 返回的 usage 结构。</p>
 <pre>{"timestamp":"2026-12-29T10:00:00+09:00","model":"gpt-5.4","id":"sample-001","usage":{"input_tokens":1000,"input_tokens_details":{"cached_tokens":500},"output_tokens":60}}</pre>
 <p>相同请求编号只计一次。请勿重复导入原生采集器已记录的请求。日志中的项目字段为 project，会话字段为 session_id，均可省略。</p>
 <p class="wrapany">${esc(state.status.dataDir)}/imports</p></div>
 <div class="dialog-actions">${btn('folder','打开导入目录','imports','','folder')}${btn('refresh','立即扫描','','primary','refresh')}</div>`);
}
async function handle(action,v,el){
 switch(action){
 case 'nav':return navigate(v);
 case 'hook':return ask('Claude Code 状态栏',v==='on'?'将 TokenScope 设为 Claude Code 状态栏。会先备份设置，仅保存额度数字与时间。':'移除 TokenScope 状态栏，保留其他 Claude 设置。','hook-save',v);
 case 'hook-save':await api('claude-hook',{enable:v==='on'});dismiss();await poll(true);return;
 case 'dismiss':dismiss();return;
 case 'period':
    localStorage.setItem('range',v);
    return updateFilter({range:v,from:'',to:'',hour:''});
 case 'live':
    await api('live',{live:!state.status.settings.live});await poll(true);
    toast(state.status.settings.live?'已开启实时更新':'已暂停自动更新');return;
 case 'refresh':
    dismiss();state.syncRequested=Date.now();updateClock();
    await api('refresh',{});setTimeout(()=>poll(true),450);return;
 case 'date':return dates();
 case 'filters':return filterDialog();
 case 'reset':
    state.q={range:state.q.range,from:state.q.from,to:state.q.to};return updateFilter({});
 case 'clear':return updateFilter({[v]:''});
 case 'app':return updateFilter({source:state.q.source===v?'':v,model:'',vendor:'',session:''});
 case 'point':{
    const p=state.report.series[+v];
    if(!p.total)return;
    let from=isoDate(p.at),to=from;
    if(state.report.unit==='hour'){state.page='history';return updateFilter({hour:String(p.at)})}
    if(state.report.unit==='month'){const d=new Date(p.at);to=isoDate(new Date(d.getFullYear(),d.getMonth()+1,0));if(to>state.report.end)to=state.report.end;if(from<state.report.start)from=state.report.start}
    return updateFilter({range:'custom',from,to});
 }
 case 'chart':state.chart=v;render();return;
 case 'ring':state.ring=v;render();return;
 case 'sort':state.sort=v;render();return;
 case 'group':state.group=v;state.sort=v==='periods'?'at':state.sort==='at'?'total':state.sort;render();return;
 case 'group-page':state.group=v;state.sort='total';return navigate('analytics');
 case 'drill':state.page='history';return updateFilter({[el.dataset.key]:v});
 case 'drill-session':state.page='history';return updateFilter({session:v});
 case 'page':state.number=Number(v);return getData(true);
 case 'detail':return detail(Number(v));
 case 'see-peer':state.page='overview';return updateFilter({device:v});
 case 'pref':{
    const flag=!state.status.settings[v];
    if(v==='showProjects'&&flag){ask('共享项目名称','配对电脑下次同步将收到本机项目目录的末级名称。关闭后会在下一次成功同步时重新匿名化。','agree-share','','开启共享');return}
    return preference({[v]:flag});
 }
 case 'agree-share':dismiss();return preference({showProjects:true});
 case 'retry-net':return preference({network:true});
 case 'rename':return dialog('本机名称',`<form id="renameform" class="form"><label>在配对电脑上显示的名称<input name="name" autocomplete="off" required maxlength="26" class="control" value="${esc(state.status.settings.name)}"></label><div class="dialog-actions"><button type="submit" class="btn primary">保存</button></div></form>`);
 case 'invite':
 case 'join':
    if(!state.status.net.active){
        ask('开启 Tailscale 同步','配对需要监听本机的 Tailscale 地址。只有配对成功的电脑可以读取用量。','connect-then',action,'开启并继续');return
    }
    if(action==='join')return dialog('输入配对码',`<form class="form" id="joinform"><label>在另一台电脑上生成配对码<textarea required name="code" class="control" placeholder="TS1-…" maxlength="160" spellcheck="false" rows="3"></textarea></label><div class="dialog-actions"><button class="btn primary" type="submit">配对并同步</button></div></form>`);
    state.invite=await api('invite',{});
    return dialog('一次性配对码',`<p class="explain">在另一台电脑的「设备」页选择「输入配对码」。此码仅可使用一次，将于 ${clock(state.invite.expires)} 失效，请勿公开。</p>
       <textarea class="control code" id="paircode" rows="3" readonly>${esc(state.invite.code)}</textarea>
       <div class="dialog-actions">${btn('revoke','作废配对码')}${btn('copy','复制配对码','','primary','copy')}</div>`);
 case 'connect-then':await preference({network:true});dismiss();return handle(v,'',el);
 case 'revoke':await api('revoke',{});dismiss();toast('配对码已作废');return;
 case 'copy':{
    const box=$('#paircode');box.select();
    try{await navigator.clipboard.writeText(box.value)}catch{if(!document.execCommand('copy')){toast('已选中配对码，请使用系统复制快捷键');return}}
    el.textContent='已复制';return;
 }
 case 'forget':return ask('解除配对','解除与 '+state.status.labels[v]+' 的配对，并移除本机保存的该设备缓存。对端保留自己的数据和旧缓存。','confirm-forget',v,'解除并移除');
 case 'confirm-forget':await api('forget',{id:v});dismiss();await poll(true);return;
 case 'units':case 'theme':
    state[action]=v;localStorage.setItem(action,v);document.documentElement.dataset[action]=v;render();return;
 case 'prices':return prices();
 case 'rate':return rateDialog(v);
 case 'rate-reset':await api('prices',{reset:true,rate:{model:v}});await poll(true);return prices();
 case 'export':{
    const r=await api('export?'+params(),{});
    dialog('CSV 已导出',`<p class="explain wrapany">${esc(r.path)}</p><div class="dialog-actions">${btn('dismiss','完成')}${btn('folder','打开所在目录','exports','primary','folder')}</div>`);return
 }
 case 'imports':return importGuide();
 case 'folder':await api('folder',{folder:v});return;
 case 'rebuild':return ask('重建本机索引','将重新统计磁盘上现有的日志。已删除的日志不会保留在新索引里。','confirm-rebuild','','开始重建');
 case 'confirm-rebuild':await api('rebuild',{confirm:true});dismiss();toast('已开始重建，完成后将自动替换索引');return;
 case 'quit':return ask('完全退出','停止后台采集和设备同步。下次打开后将补读期间新增的记录。','confirm-quit','','完全退出');
 case 'confirm-quit':await api('exit',{});state.quit=true;dismiss();$('#view').innerHTML=empty('已退出','重新运行 TokenScope 即可继续采集');return
 }
}
async function submitForm(f){
 const v=Object.fromEntries(new FormData(f));
 switch(f.id){
 case 'filters':case 'search':return updateFilter(v);
 case 'dateform':
    if(v.from>v.to)throw Error('结束日期不能早于开始日期');
    return updateFilter({...v,range:'custom',hour:''});
 case 'renameform':await preference({name:v.name.trim()});dismiss();break;
 case 'joinform':await api('pair',{code:v.code.trim()});dismiss();await poll(true);toast('配对成功，正在同步');break;
 case 'priceform':
    for(const n of ['input','output','read','write','long'])v[n]=Number(v[n]);
    await api('prices',{rate:v});await poll(true);await prices();break
 }
}
function init(){
 $('#menu').innerHTML=Object.entries(routes).filter(([k])=>k!=='settings').map(([k,v])=>`<button data-action="nav" data-value="${k}">${icon(v[2],17)}<span>${v[0]}</span></button>`).join('');
 $('#refresh').innerHTML=icon('refresh',19);$('#settings').innerHTML=icon('settings',20);
 document.addEventListener('click',async e=>{
   const el=e.target.closest('[data-action]');if(!el||el.disabled||el.dataset.pending||!state.status)return;
   e.preventDefault();el.dataset.pending='1';hideTip();
   try {await handle(el.dataset.action,el.dataset.value||'',el)}catch(err){softError(err)}
   finally{delete el.dataset.pending}
 });
 document.addEventListener('submit',async e=>{
   e.preventDefault();const f=e.target,b=f.querySelector('[type="submit"]');if(b)b.disabled=true;
   try{await submitForm(f)}catch(err){softError(err)}finally{if(b)b.disabled=false}
 });
 document.addEventListener('change',e=>{
   const el=e.target;
   if(el.id==='device')updateFilter({device:el.value}).catch(softError);
   if(el.id==='seconds')preference({seconds:Number(el.value)}).catch(softError)
 });
 document.addEventListener('visibilitychange',()=>{if(!document.hidden)poll()});
 document.addEventListener('pointermove',e=>{
    const el=e.target.closest('[data-point],[data-tip]');
    if(el&&!$('#dialog').open)showTip(el,e);else hideTip()
 });
 document.addEventListener('focusin',e=>{if(e.target.matches('[data-point],[data-tip]'))showTip(e.target,e);else hideTip()});
 document.addEventListener('focusout',hideTip);
 document.addEventListener('pointerleave',hideTip);
 window.addEventListener('scroll',hideTip,true);
 $('#dialog').addEventListener('click',e=>{if(e.target!==$('#dialog'))return;const b=e.target.getBoundingClientRect();if(e.clientX<b.left||e.clientX>b.right||e.clientY<b.top||e.clientY>b.bottom)dismiss()});
 $('#dialog').addEventListener('close',()=>{state.modal=null;poll()});
 document.addEventListener('keydown',e=>{
    if((e.ctrlKey||e.metaKey)&&e.key==='r'){e.preventDefault();if(state.status)handle('refresh').catch(softError)}
    if((e.ctrlKey||e.metaKey)&&e.key==='f'&&!$('#dialog').open&&state.report){e.preventDefault();filterDialog()}
 });
 tick()
}
init();

