'use strict';
function quotaExpired(q,now){
 return q.reset ? q.reset<=now : !!q.minutes && now-q.at>=q.minutes*60000
}
function quotaAge(q,now){
 const ago=Math.max(0,Math.floor((now-q.at)/60000));
 return ago<1?'刚刚':ago<60?ago+' 分钟前':ago<1440?Math.floor(ago/60)+' 小时前':Math.floor(ago/1440)+' 天前'
}
function quotaRemaining(q){return Math.max(0,100-q.used)}
function qPct(n){return Number(n.toFixed(2))+'%'}
function quotaGroups(id,app){
 const s=state.status, map=new Map();
 let items=(s.allowances?.[id]||[]).filter(q=>q.source===app);
 if(!items.length&&id==='local'&&app==='Codex')items=(s.quotas||[]).map(q=>({...q,source:app,label:q.minutes%1440===0?q.minutes/1440+' 天':q.minutes/60+' 小时',via:'Codex'}));
 for(const q of items){
  const k=app==='Antigravity'&&!q.credits&&!q.minutes?[q.used,q.reset,q.at].join('/'):q.label;
  if(!map.has(k))map.set(k,{...q,labels:[]});
  map.get(k).labels.push(q.label);
 }
 return [...map.values()].map(q=>{
   if(q.labels.length>1)q.label=[...new Set(q.labels.map(l=>l.replace(/ \((?:High|XHigh|Medium|Low)\)$/i,'')))].join('、');
   return q
 })
}
function quotaStrip(){
 const id=state.q.device||'local',s=state.status;
 const items=['Codex','Claude Code','Antigravity'].filter(a=>!state.q.source||a===state.q.source).map(a=>{
  const rows=quotaGroups(id,a).filter(q=>!q.credits&&!quotaExpired(q,s.now));
  if(!rows.length)return '';
  if(a==='Antigravity'&&rows.some(q=>q.minutes===10080)){
   const summary=[[300,'5 小时'],[10080,'周']].map(([m,l])=>{
    const group=rows.filter(q=>q.minutes===m);
    return group.length?l+' '+qPct(Math.min(...group.map(quotaRemaining))):'';
   }).filter(Boolean).join(' · ');
   return `<span>${mascot(a,23)} Antigravity · 最低剩余 <b>${summary}</b>${s.now-rows[0].at>600000?'<small>'+quotaAge(rows[0],s.now)+'</small>':''}</span>`;
  }
  const q=rows.reduce((a,b)=>a.used>=b.used?a:b);
  const label=a==='Antigravity'?'最低剩余':q.label+'剩余';
  return `<span>${mascot(a,23)} ${a} · ${label} <b>${qPct(quotaRemaining(q))}</b>${s.now-q.at>600000?'<small>'+quotaAge(q,s.now)+'</small>':''}</span>`
 }).join('');
 return `<button data-action="nav" data-value="quota" class="panel quota-strip"><strong>${id==='local'?'本机':'设备'}额度</strong>${items||'<span>查看采样时间与接入状态</span>'}<i>查看全部 ${icon('next',14)}</i></button>`
}
function quotaItem(q,s){
 const expired=quotaExpired(q,s.now),left=quotaRemaining(q);
 const color=q.credits?'var(--ink)':expired?'var(--muted)':left<15?'var(--danger)':left<35?'#ec984c':'var(--green)';
 const value=q.credits?raw(q.used):expired?'上次已用 '+qPct(q.used):(s.now-q.at>600000?'上次剩余 ':'剩余 ')+qPct(left);
 const dt=q.reset-s.now, minutes=Math.ceil(dt/60000);
 const when=minutes>=1440?Math.floor(minutes/1440)+' 天 '+Math.floor(minutes%1440/60)+' 小时':minutes>=60?Math.floor(minutes/60)+' 小时 '+minutes%60+' 分钟':minutes+' 分钟';
 const reset=expired?'采样已过期，等待更新':q.reset?dateTime(q.reset)+' 重置 · 还有 '+when:q.credits?'客户端报告的可用积分':'未提供重置时间';
 return `<div class="limit-row"><div class="limit-name"><b>${esc(q.label)}</b><strong style="color:${color}">${value}</strong></div>
 ${!q.credits&&!expired?progress(left,color):''}
 <div class="limit-meta sub"><span>${!q.credits&&!expired?'已用 '+qPct(q.used)+' · ':''}${reset}</span><span>${esc(q.via)} · ${dateTime(q.at,true)} 采样（${quotaAge(q,s.now)}）</span></div>
 ${q.labels.length>1?`<details data-group="${esc(q.label)}"><summary>${q.labels.length} 个模型选项的余额和重置时间相同</summary><p>${q.labels.map(esc).join('、')}</p></details>`:''}</div>`;
}
function quotaPage(){
 const s=state.status;
 const help={'Codex':'等待 Codex 写入有效的额度快照。','Claude Code':'等待 Claude 桌面端写入套餐历史或 Claude Code 状态栏上报。','Antigravity':'打开已登录的 Antigravity 客户端后，点击刷新。'};
 const blocks=Object.entries(s.labels).sort(([a],[b])=>a==='local'?-1:b==='local'?1:0).map(([id,name])=>{
  const peer=s.net.peers.find(p=>p.id===id);
  return `<div class="limit-device">${icon('desktop',16)} ${id==='local'?'本机':esc(name)+' · '+(!s.net.active||peer?.error?'上次同步的快照':'配对设备')}</div><div class="limit-grid">${Object.keys(help).map(a=>{
   const rows=quotaGroups(id,a);
   return `<section class="panel limit-card"><h2>${mascot(a,38)}${a}</h2>${rows.length?rows.map(q=>quotaItem(q,s)).join(''):`<p>${id==='local'?help[a]:'对端暂未提供有效快照。'}</p>`}${a==='Antigravity'&&rows.length&&!rows.some(q=>q.minutes===10080)?'<p>当前快照未提供周额度。</p>':''}${id==='local'&&a==='Claude Code'&&rows.length&&rows.every(q=>s.now-q.at>600000)?'<p>上方为最近采样。点击刷新额度可静默查询 Claude Code CLI。</p>':''}</section>`
  }).join('')}</div>`
 }).join('');
 return blocks+`<div class="panel prose quota-guide"><h2>额度来源</h2><p>按设备展示账号快照。同一账号在多台电脑上的比例不能相加。额度与日期筛选、API 估价无关。请留意每条记录的采样时间。</p>
 <p>Codex 读取会话额度，Claude 选用较新记录。实时更新时每 10 分钟通过 CLI 静默查询，桌面历史和状态栏提供补充。Antigravity 每 30 秒从本机客户端读取各模型组的 5 小时和周额度，旧客户端可能只提供模型余量，积分按客户端原始单位列出。关闭客户端后保留最后一次快照。</p>
 <div class="setting"><div><h3>Claude 自动刷新</h3><p>${esc(s.claudeNote||"")}</p><p>${s.claudeHook==='headless'?'请在桌面程序中管理状态栏。':s.claudeHook==='enabled'?'已配置。仅交互式终端上报，桌面会话不会触发。':s.claudeHook==='custom'?'已有其他状态栏，保留原配置。可在原脚本中把标准输入同时传给 TokenScope --claude-status。':'启用后，Claude Code 终端会显示套餐余量并将快照传给本机。桌面版独立读取。'}</p></div>
 ${['headless','custom'].includes(s.claudeHook)?'':btn('hook',s.claudeHook==='enabled'?'取消接入':'接入状态栏',s.claudeHook==='enabled'?'off':'on','small')}</div></div>`;
}
