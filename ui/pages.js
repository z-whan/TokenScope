'use strict';
const routes={overview:['总览','用量总览','grid'],analytics:['分析','用量分析','chart'],quota:['额度','套餐额度','pulse'],history:['明细','请求明细','list'],devices:['设备','设备与同步','devices'],settings:['设置','偏好设置','settings']};
const filters={device:'设备',source:'应用',model:'模型',vendor:'模型厂商',kind:'会话类型',project:'项目',session:'会话',q:'关键词',hour:'小时'};
const periods={today:'今天',yesterday:'昨天','24h':'近 24 小时','7d':'近 7 天','30d':'近 30 天',week:'本周',month:'本月',year:'今年',all:'累计',custom:'所选期间'};
const periodName=r=>periods[r.filter.range]||'所选期间';
const btn=(action,text,value='',cls='',ico='')=>`<button class="btn ${cls}" data-action="${action}" data-value="${esc(value)}">${ico?icon(ico,16):''}${esc(text)}</button>`;
const rowLink=(action,value,text='查看全部')=>`<button class="link" data-action="${action}" data-value="${esc(value)}">${esc(text)}${icon('next',14)}</button>`;
const opt=(value,label,sel)=>`<option value="${esc(value)}" ${sel===value?'selected':''}>${esc(label)}</option>`;
const keyFor={apps:'source',models:'model',vendors:'vendor',projects:'project',roles:'kind',devices:'device',topSessions:'session'};
const groupNames={models:'模型',vendors:'厂商',apps:'应用',periods:'时间',projects:'项目',devices:'设备',roles:'会话类型',topSessions:'会话'};
function header(){
 const s=state.status,q=state.q, data=['overview','analytics','history'].includes(state.page);
 const n=Object.keys(filters).filter(k=>q[k]&&k!=='device').length;
 let buttons='';
 if(data){
    const current=periods[q.range];
    const more=['today','7d','30d','all'].includes(q.range);
    buttons=`<div class="toolbar">
       <label class="field device-select">${icon('desktop',16)}<select id="device" aria-label="设备筛选">${opt('','全部设备',q.device)}${Object.entries(s.labels).map(([id,v])=>opt(id,id==='local'?'仅本机':v,q.device)).join('')}</select>${icon('down',14)}</label>
       <div class="period">${segmented('period',[['today','今天'],['7d','近 7 天'],['30d','近 30 天'],['all','全部']],q.range)}
       <button data-action="date" class="datebtn ${more?'':'on'}" aria-label="其他日期" title="其他日期">${icon('calendar',17)}${more?'':esc(current)}</button></div>
       <button data-action="filters" class="btn ${n?'highlight':''}" aria-label="打开筛选">${icon('filter',16)}筛选${n?' '+n:''}</button>
    </div>`;
 }
 if(state.page==='quota')buttons=btn('refresh','刷新额度','','','refresh');
 if(state.page==='devices')buttons=btn('refresh','立即同步','','','refresh');
 if(state.page==='settings')buttons=btn('prices','模型单价','','','dollar');
 $('#heading').innerHTML=`<div class="heading"><div class="hgroup"><h1>${routes[state.page][1]}</h1><span id="updated" class="sub"></span></div>${buttons}</div>`;
 $('#filterline').innerHTML=data?Object.entries(filters).map(([k,name])=>q[k]&&k!=='device'?`<button class="chip" data-action="clear" data-value="${k}">${name} · ${esc(k==='hour'?dateTime(+q[k]):q[k])} ${icon('close',13)}</button>`:'').join('')+(n>1?btn('reset','清空筛选','','plain'):''):'';
 if(n&&data&&$('#filterline').innerHTML)$('#filterline').className='chips';else $('#filterline').className='';
 updateClock();
}
function countedCost(r){return `<span title="${r.priced?usd(r.usd,6):'没有对应的公开单价'}${r.priced<r.total?' · 已估价 '+pct(r.priced,r.total):''}">${money(r)}${r.priced&&r.priced<r.total?'<sup>*</sup>':''}</span>`}
function groupLabel(row,group){
 if(group==='periods')return `<button class="item-name" data-action="point" data-value="${row.index}">${icon('calendar',17)}${esc(row.label)}</button>`;
 const main=group==='topSessions'?esc(row.project)+' · '+esc(row.name):esc(row.name);
 const iconPart=group==='devices'?icon('desktop',19):group==='projects'?icon('folder',19):group==='vendors'&&row.key==='DeepSeek'?mascot('DeepSeek',26):row.app?modelArt(row.app,group==='models'?row.name:'',26):icon('token',18);
 return `<button data-action="drill" data-value="${esc(row.key)}" data-key="${keyFor[group]}" title="${esc(row.name)} · 查看明细" class="item-name">${iconPart}<span>${main}</span></button>`;
}
function table(r,group='models',preview=false){
 let rows=group==='periods'?r.series.map((p,index)=>({...p,index,label:r.unit==='hour'&&r.start!==r.end?dateTime(p.at).slice(0,-3):p.label})).filter(p=>p.requests):r[group]||[];
 const sort=preview?'total':state.sort;
 rows=[...rows].sort((a,b)=>(b[sort]||0)-(a[sort]||0));
 const hasMore=rows.length>5;if(preview)rows=rows.slice(0,5);
 const total=r.totals.total;
 const title=group==='periods'?({hour:'小时',day:'日期',month:'月份'})[r.unit]:groupNames[group];
 const th=(k,label)=>preview?`<th>${label}</th>`:`<th><button data-action="sort" data-value="${k}" class="sort ${sort===k?'active':''}">${label}${sort===k?' ↓':''}</button></th>`;
 const head=preview?`<div class="section-title"><h2>模型用量</h2>${rowLink('group-page','models',hasMore?'查看全部':'详细分析')}</div>`:
 `<div class="section-title wrapped">${segmented('group',Object.entries(groupNames),group,'mini')}${btn('export','导出明细','','small','download')}</div>`;
 const body=rows.map(row=>{
    const share=pct(row.total,total);
    return `<tr><td>${groupLabel(row,group)}</td><td class="tnum">${nice(row.total)}</td>
    <td><div class="proportion">${progress(row.total/total*100,design(row.app||'Codex').color)}<span>${share}</span></div></td>
    ${preview?'':`<td>${nice(row.input)}</td><td>${nice(row.read)}</td><td>${nice((row.write||0)+(row.long||0))}</td><td>${nice(totalOut(row))}</td><td>${nice(row.think)}</td>`}
    <td>${raw(row.requests)}</td><td>${readRate(row)}</td><td>${countedCost(row)}</td></tr>`
 }).join('');
 return `<div class="panel table-panel">${head}${!rows.length?empty():`<div class="table-cover"><table><thead><tr>${group==='periods'?th('at',title):'<th>'+title+'</th>'}${th('total','总 Token')}<th>用量占比</th>
 ${preview?'':th('input','普通输入')+th('read','缓存读')+'<th>缓存写</th><th>输出合计</th>'+th('think','其中推理')}
 ${th('requests','请求数')}<th>命中率</th>${th('usd','估算 USD')}</tr></thead>
 <tbody>${body}</tbody></table></div>`}
 ${!preview?`<div class="table-info sub">${group==='topSessions'?'列出用量最高的 100 个会话。':''}${group==='periods'?'点击时间逐级查看用量。':'点击名称查看请求明细。'}厂商按模型名识别。输出合计包含推理。带 * 的费用仅覆盖部分 Token，— 表示无单价。</div>`:''}</div>`;
}
function overview(r){
 let note='';
 if(r.totals.total>r.totals.priced){
    const miss=r.models.filter(x=>x.priced<x.total);
    note=`<button class="hint" data-action="prices">${icon('info',15)}<span>有 ${miss.length} 个模型的部分或全部用量未计价（${compact(r.totals.total-r.totals.priced)} tokens）。估值不代表订阅扣款。</span>查看单价 ${icon('next',13)}</button>`;
 }
 return metrics(r)+providerCards(r)+quotaStrip()+`<div class="chart-grid">${trend(r)}${donut(r)}</div>`+table(r,'models',true)+note;
}
function analytics(r){
 const t=r.totals;
 const peak=r.series.reduce((a,b)=>a.total>b.total?a:b,{total:0});
 return `<div class="panel metrics">
 ${metric('请求次数',raw(t.requests),raw(r.sessions)+' 个会话 · '+r.busyDays+' 个活跃日','list')}
 ${metric('平均每次请求',nice(t.requests?Math.round(t.total/t.requests):0),'中位数 '+short(r.p50)+' · P95 '+short(r.p95),'token','每次有用量记录的推理请求。一次对话往往包含多次请求。')}
 ${metric('缓存读取节省',t.priced?usd(t.saved):'—','以普通输入价格为基准','cache','缓存读取量乘普通输入与缓存读取的差价，未扣缓存写入等额外成本。')}
 ${metric('峰值'+({hour:'小时',day:'日',month:'月'}[r.unit]),nice(peak.total),peak.label?esc(peak.label)+' · '+raw(peak.requests)+' 次请求':'暂无数据','chart')}
 </div>${table(r,state.group)}${heatmap(r)}
 <div class="duo"><div class="panel"><div class="section-title"><h2>使用节奏</h2></div>
 ${kv('扣除缓存读取后',nice(t.total-(t.read||0)))}${kv('日均用量（含无用量日）',nice(Math.round(t.total/Math.max(1,r.days))))}
 ${kv('有请求的分钟数',raw(r.activeMinutes))}${kv('单次最高',nice(t.max))}${kv('首条记录',dateTime(t.first,true))}${kv('最近记录',dateTime(t.last,true))}
 </div><div class="panel"><div class="section-title"><h2>估算费用拆分</h2>${rowLink('prices','','单价表')}</div>
 ${costParts(t).map(([n,c,color])=>kv(dot(color)+n,t.priced?usd(c,3):'—')).join('')}
 ${kv('未计价 Token',nice(t.total-t.priced))}${kv('长上下文加价请求',raw(t.longContext)+' 次')}</div></div>
 <div class="panel"><div class="section-title"><h2>更多时间范围</h2><span class="sub">沿用当前筛选</span></div><div class="period-grid">
 ${[['today','今天'],['yesterday','昨天'],['week','本周'],['month','本月'],['all','全部历史']].map(([k,label])=>`<button data-action="period" data-value="${k}"><span>${label}</span><strong>${nice(r[k].total)}</strong><span>${money(r[k])}</span></button>`).join('')}
 </div></div>`;
}
function historyView(r){
 const body=r.details.map((d,i)=>`<tr><td><button class="link time" data-action="detail" data-value="${i}">${dateTime(d.at)}</button></td>
 <td><button class="item-name" data-action="detail" data-value="${i}">${modelArt(d.app,d.model,25)}<span title="${esc(d.model)}">${esc(d.model)}</span></button></td>
 <td class="tl"><div class="crop" title="${esc(d.project)}">${esc(d.project)}</div></td>
 <td class="tnum">${raw(d.total)}</td><td>${raw(d.input)}</td><td>${raw(d.read)}</td><td>${raw((d.write||0)+(d.long||0))}</td>
 <td>${raw(totalOut(d))}</td><td>${raw(d.think)}</td><td>${d.priced?usd(d.usd,4):'—'}</td>
 <td><button class="miniicon" data-action="detail" data-value="${i}" aria-label="请求详情">${icon('next',16)}</button></td></tr>`).join('');
 return `<div class="panel table-panel history">
 <div class="section-title wrapped"><div class="inline"><h2>${raw(r.totals.requests)} 次请求</h2><span class="sub">${nice(r.totals.total)} tokens · ${money(r.totals)}</span></div>
 <div class="inline"><form id="search" class="search">${icon('search',16)}<input name="q" aria-label="搜索记录" maxlength="90" placeholder="模型、项目或会话" value="${esc(state.q.q||'')}"></form>${btn('export','导出 CSV','','','download')}</div></div>
 ${body?`<div class="table-cover"><table><thead><tr><th>本地时间</th><th class="tl">应用 / 模型</th><th class="tl">项目</th><th>总 Token</th><th>普通输入</th><th>缓存读</th><th>缓存写</th><th>输出合计</th><th>其中推理</th><th>估算 USD</th><th></th></tr></thead><tbody>${body}</tbody></table></div>
 <div class="pagination"><span class="sub">最新在前 · 点击时间或模型查看详情</span>
 <div class="inline"><button class="btn small" data-action="page" data-value="1" ${r.page===1?'disabled':''}>首页</button><button class="btn small" data-action="page" data-value="${r.page-1}" ${r.page===1?'disabled':''}>${icon('prev',14)}</button><span>${r.page} / ${r.pages}</span><button class="btn small" data-action="page" data-value="${r.page+1}" ${r.page===r.pages?'disabled':''}>${icon('next',14)}</button><button class="btn small" data-action="page" data-value="${r.pages}" ${r.page===r.pages?'disabled':''}>末页</button></div></div>`:empty()}</div>`;
}
function detail(index){
 const d=state.report.details[index];
 if(!d)return;
 dialog('请求详情',`<div class="detail-name">${modelArt(d.app,d.model,44)}<div><h3>${esc(d.model)}</h3><span class="sub">${esc(d.app)} · ${esc(d.kind)} · ${dateTime(d.at,true)}</span></div></div>
 ${kv('设备',esc(state.status.labels[d.device]))}${kv('项目',esc(d.project))}
 ${kv('匿名会话',esc(d.session))}
 ${breakdown(d).map(([n,v,c])=>kv(dot(c)+n,raw(v))).join('')}
 ${d.long?kv('其中长时缓存写入',raw(d.long)):''}
 ${kv('总 Token',raw(d.total))}${kv('API 估算费用',d.priced?usd(d.usd,6):'暂无单价')}
 <div class="dialog-actions">${btn('drill-session','同一会话',d.session)}${btn('dismiss','完成','','primary')}</div>`);
}
function kv(k,v){return `<div class="kv"><span>${k}</span><b>${v}</b></div>`}
function toggle(key,active,label,help,locked=false){
 return `<div class="setting"><div><h3>${esc(label)}</h3><p>${esc(help)}</p></div><button class="live" aria-label="${esc(label)}" data-action="pref" data-value="${key}" role="switch" aria-checked="${active}" ${locked?'disabled':''}><i></i></button></div>`;
}
function devices(){
 const s=state.status,c=s.settings,n=s.net;
 const address=n.active?esc(n.ip)+':'+n.port:'未监听网络';
 return `<div class="duo devices"><div class="panel">
 <div class="section-title"><h2>本机</h2>${btn('rename','改名','','small','edit')}</div>
 <div class="my-device"><div class="machine-icon">${icon(s.os==='darwin'?'laptop':'desktop',30)}</div><div><h3>${esc(c.name)}</h3><span class="sub">${platform(s.os)} · ${address}</span></div></div>
 ${toggle('network',c.network,'Tailscale 同步','仅允许已配对的电脑交换用量，不开放网页和管理接口。')}
 ${n.error?`<div class="errorline">${esc(n.error)} ${btn('retry-net','重试','','small')}</div>`:''}
 ${toggle('showProjects',c.showProjects,'共享项目名称','默认使用每台电脑独立的匿名代号。开启后仅共享目录末级名称。')}
 </div><div class="panel pairing"><div class="section-title"><h2>连接另一台电脑</h2>${icon('link',20)}</div>
 <ol><li>两台电脑登录同一 Tailscale 网络，分别运行 TokenScope。</li><li>在两端开启同步，一端生成配对码，在另一端粘贴。</li><li>配对一次即可双向汇总。多台设备需要两两配对。</li></ol>
 <div class="inline">${btn('invite','生成配对码','','primary','plus')}${btn('join','输入配对码','','','link')}</div></div></div>
 <div class="panel"><div class="section-title"><h2>已配对设备 <span class="muted">${n.peers.length}</span></h2><span class="sub">只同步各自的本机记录</span></div>
 ${n.peers.map(p=>`<div class="peer"><div class="machine-icon">${icon(p.os==='darwin'?'laptop':'desktop',24)}</div>
 <div class="grow"><h3>${esc(p.name)} ${tag(!n.active?'已暂停':p.syncing?'同步中':p.error?'离线':p.last?'已同步':'待同步',p.error?'#df8455':'#13a380')}</h3>
 <p>${platform(p.os)} · ${esc(p.ip)} · ${raw(p.count)} 条记录 · 上次同步 ${dateTime(p.last,true)}</p>${p.error?`<p class="dangertext">${esc(p.error)}</p>`:''}</div>
 ${btn('see-peer','查看用量',p.id,'small')}${btn('forget','解除配对',p.id,'small dangertext')}</div>`).join('')||empty('还没有配对的设备','可以继续只在本机使用。远端离线时会保留最近一次同步数据。')}
 </div>
 <div class="info-note">${icon('shield',20)}<span>面板只在本机开放。开启后经 Tailscale 传输设备名、额度快照、逐次用量、时间、模型、类型、匿名请求与会话编号和项目代号，不传输提示词、回复、凭据或完整路径。关闭同步会保留缓存。解除配对会清除本机保存的对端缓存，另一端需单独清除。</span></div>`;
}
function platform(os){return ({windows:'Windows',darwin:'macOS',linux:'Linux'})[os]||'其他设备'}
function settings(){
 const s=state.status,c=s.settings,scan=s.scan;
 const info=(scan.sources||[]).map(d=>`<div class="source"><div class="inline">${mascot(d.source,31)}<div><h3>${esc(d.source)}</h3>
 <p>${raw(d.files)} 个文件${d.databases?' · SQLite 已接入':''}${d.compressed?' · '+d.compressed+' 份压缩记录':''}${d.bytes?' · '+fileSize(d.bytes):''}</p></div></div>
 ${d.errors||d.bad?tag((d.errors||0)+' 个读取错误 · '+(d.bad||0)+' 条异常','#e07350'):d.files?tag('已发现','#168a73'):tag('未发现','#8490a5')}</div>`).join('');
 return `<div class="duo"><div class="panel"><div class="section-title"><h2>显示与后台</h2></div>
 ${toggle('live',c.live,'实时更新','关闭后暂停自动采集，可随时手动刷新。')}
 <div class="setting"><h3>读取间隔</h3><select class="control" id="seconds">${[1,2,5,10,30,60].map(n=>opt(n,n+' 秒',c.seconds)).join('')}</select></div>
 ${s.os==='windows'?toggle('hotkey',c.hotkey,'全局快捷键 Ctrl + Alt + U',c.hotkey?(s.hotkeyActive?'快捷键已注册，可直接唤起面板。':'正在注册或快捷键已被占用。'):'关闭后仍可点托盘图标打开。'):''}
 ${toggle('startup',c.startup,'登录时启动','登录后只在后台运行，不自动弹出面板。',s.os==='linux')}
 <div class="setting"><h3>界面外观</h3>${segmented('theme',[['system','跟随系统'],['light','浅色'],['dark','深色']],state.theme,'mini')}</div>
 <div class="setting"><h3>数字显示</h3>${segmented('units',[['auto','K / M / B'],['cn','万 / 亿'],['full','完整数字']],state.units,'mini')}</div>
 <div class="setting"><div><h3>API 单价表</h3><p>快照日期 ${s.priceDate} · USD / 百万 tokens</p></div>${btn('prices','查看和编辑','','small')}</div>
 </div><div class="panel"><div class="section-title"><h2>本机数据源</h2>${btn('refresh','立即扫描','','small','refresh')}</div>
 ${info||'<p>等待首次扫描完成</p>'}
 <div class="setting"><div><h3>导入其他用量</h3><p>支持本地 API 用量 JSONL 文件</p></div>${btn('imports','导入说明','','small')}</div>
 <div class="setting"><div><h3>本机索引</h3><p class="wrapany">${esc(s.dataDir)}</p></div>${btn('folder','打开目录','','small','folder')}</div>
 </div></div>
 <div class="panel"><div class="section-title"><h2>统计口径</h2></div>
 <div class="prose"><p>按本机时区划分自然日，周一为一周起点。用量包含普通输入、缓存读写、普通输出、可识别的推理及未分类项。缓存命中率按缓存读取量占所有输入的比例计算。</p>
 <p>Codex 使用逐次记录，跳过重复快照和继承历史。Claude Code 按消息编号合并内容块。Antigravity 按会话和步骤合并副本。仅能统计写入受支持日志的请求，网页聊天、未留存的历史及部分内部调用可能缺失。</p>
 <p>金额按公开标准文本 API 费率重新估算，长上下文逐条判断。缓存写入按日志区分短时、长时，未给期限时按短时价。未考虑套餐、折扣、工具费、图像等独立计价项目。无单价记录只计用量。自定义单价仅影响本机显示。</p></div>
 <div class="setting"><div><h3>重建本机索引</h3><p>重新扫描现存日志，已从磁盘移除的历史记录将从本机统计中消失。</p></div>${btn('rebuild','重建索引','','small')}</div>
 <div class="setting"><div><h3>退出 TokenScope</h3><p>关闭面板仍保留后台进程。完全退出会停止采集和同步。</p></div>${btn('quit','完全退出','','small dangertext','power')}</div></div>`;
}
function fileSize(x){return x>1073741824?(x/1073741824).toFixed(2)+' GB':x>1048576?(x/1048576).toFixed(1)+' MB':Math.ceil(x/1024)+' KB'}

