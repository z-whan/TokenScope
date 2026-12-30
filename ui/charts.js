'use strict';
const $=s=>document.querySelector(s);
const $$=s=>[...document.querySelectorAll(s)];
const escapeMap={'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'};
const esc=v=>String(v??'').replace(/[&<>"']/g,c=>escapeMap[c]);
const raw=n=>Number(n||0).toLocaleString('zh-CN');
const compact=(n,dec=2)=>{
 n=Number(n||0);
 if(state.units==='full')return raw(n);
 const units=state.units==='cn'?[[1e8,'亿'],[1e4,'万']]:[[1e9,'B'],[1e6,'M'],[1e3,'K']];
 for(const [a,b] of units)if(Math.abs(n)>=a)return (n/a).toFixed(dec).replace(/\.?0+$/,'')+b;
 return raw(n);
};
const short=(n,token=true)=>{
 if(token&&state.units==='cn')return compact(n,1);
 if(n>=1e9)return +(n/1e9).toFixed(1)+'B';
 if(n>=1e6)return +(n/1e6).toFixed(1)+'M';
 if(n>=1e3)return +(n/1e3).toFixed(1)+'K';
 return raw(n);
};
const pct=(a,b,d=1)=>!b?'—':a&&a/b<.001?'<0.1%':(100*(a||0)/b).toFixed(d)+'%';
const usd=(x,d=2)=>'$'+Number(x||0).toLocaleString('en-US',{minimumFractionDigits:d,maximumFractionDigits:d});
const money=(r,d=2)=>!r?.priced?'—':r.usd>0&&r.usd<.01?'<$0.01':usd(r.usd,d);
const nice=n=>`<span title="${raw(n)} tokens">${compact(n)}</span>`;
const readRate=m=>pct(m.read,(m.input||0)+(m.write||0)+(m.long||0)+(m.read||0));
const totalOut=m=>(m.output||0)+(m.think||0);
const dateTime=(ts,full=false)=>ts?(full?isoDate(ts):isoDate(ts).slice(5).replace('-','/'))+' '+clock(ts):'—';
const clock=ts=>ts?new Date(ts).toLocaleTimeString('zh-CN',{hour12:false,hour:'2-digit',minute:'2-digit',second:'2-digit'}):'—';
const isoDate=ts=>{const d=new Date(ts);return new Date(d.getTime()-d.getTimezoneOffset()*6e4).toISOString().slice(0,10)};
const tag=(n,color)=>`<span class="tag" style="--c:${color||'var(--accent)'}">${esc(n)}</span>`;
const dot=c=>`<i class="dot" style="background:${c}"></i>`;
const icoLabel=(i,s)=>icon(i,16)+s;
const desc=(s)=>`<button class="infobtn" data-tip="${esc(s)}" aria-label="${esc(s)}">${icon('info',15)}</button>`;
const progress=(n,color='var(--accent)')=>`<div class="meter"><i style="width:${Math.min(100,Math.max(0,n||0))}%;background:${color}"></i></div>`;
const empty=(s='此范围没有用量记录',help='试试更长的时间范围或清除筛选条件')=>`<div class="empty">${icon('chart',28)}<strong>${esc(s)}</strong><span>${esc(help)}</span></div>`;
const breakdown=m=>[
 ['普通输入',m.input||0,'#4968ee'],['缓存读取',m.read||0,'#47c1b1'],['缓存写入',(m.write||0)+(m.long||0),'#f0ac55'],
 ['普通输出',m.output||0,'#9b78e6'],['推理输出',m.think||0,'#e97d9d'],['未分类',m.extra||0,'#9ba7b9']
].filter((x,i)=>i<5||x[1]);
const costParts=m=>[['普通输入',m.inputUSD,'#4968ee'],['缓存读取',m.readUSD,'#47c1b1'],['缓存写入',m.writeUSD,'#f0ac55'],['全部输出',m.outputUSD,'#9b78e6']];
function metric(label,value,note,ic,detail=''){
 return `<div class="kpi"><div class="muted kpilabel">${icon(ic,17)}${esc(label)}${detail?desc(detail):''}</div><strong class="kpinum">${value}</strong><div class="sub">${note}</div></div>`;
}
function delta(now,prev){
 if(!prev || !now)return '';
 const v=(now-prev)*100/prev;
 return `<span class="delta ${v>=0?'more':'less'}">${v>=0?'↗':'↘'} ${Math.abs(v)>=1000?'999%+':Math.abs(v).toFixed(1)+'%'}</span>`;
}
function metrics(r){
 const t=r.totals, isToday=r.filter.range==='today';
 const comp=r.filter.range==='all'?'':delta(t.total,r.previous.total);
 const label=periodName(r);
 const partial=t.total-t.priced;
 const costNote=t.total?(partial?'已计价 '+pct(t.priced,t.total):'已覆盖全部 Token'):'暂无可计价记录';
 return `<div class="panel metrics">
 ${metric(isToday?'今日 Token':label+' Token',nice(t.total),comp?comp+'<span>较上期同期</span>':raw(t.requests)+' 次请求 · '+raw(r.sessions)+' 个会话','token','每次请求的输入与输出总和，包含缓存和推理。与上一等长时段的相同进度比较。')}
 ${metric(isToday?'近一分钟 Token':'今日 Token',nice(isToday?r.minute.total:r.today.total),isToday?raw(r.minute.requests)+' 次请求':raw(r.today.requests)+' 次请求 · '+money(r.today),'pulse',isToday?'最近 60 秒内有完整用量记录的请求。':'今天零点至今，沿用当前应用和设备筛选，与所选日期无关。')}
 ${metric('API 估算费用',money(t),costNote+' · USD','dollar','按公开标准 API 费率估算，未计价模型保留用量。订阅实际支出以服务商账单为准。')}
 ${metric('缓存命中率',readRate(t),'读取 '+nice(t.read)+' tokens','cache','缓存读取量 ÷ 输入总量。输入总量包含普通输入、缓存读取和缓存写入。')}
 </div>`;
}
function providerCards(r){
 const found=new Set([...(state.status.scan.sources||[]).filter(s=>s.files).map(s=>s.source),...r.options.source]);
 if(!found.size)return '';
 const list=Object.keys(apps).filter(n=>found.has(n));
 const rows=r.cardApps||r.apps,base=rows.reduce((n,a)=>n+a.total,0);
 return `<div class="providers ${list.length===4?'four':''}" style="--num:${Math.min(list.length,3)}">${list.map(name=>{
  const item=rows.find(a=>a.key===name),x=item||{total:0,requests:0},a=design(name);
  const active=r.filter.source;
  return `<button data-action="app" data-value="${name}" aria-label="筛选 ${name} 用量" aria-pressed="${active===name}" class="provider ${a.tag} ${active&&active!==name?'inactive':''}" style="--c:${a.color}">
  <div class="p-info"><div class="p-title">${dot(a.color)}${name}${icon('next',14)}</div>
  <div class="p-num" title="${raw(x.total)} tokens">${compact(x.total)}<span>${base&&x.total?pct(x.total,base):''}</span></div>
  <div class="p-sub" title="${x.total>x.priced?'仅估算有单价的部分 · 覆盖 '+pct(x.priced,x.total):'按 API 标准单价估算'}">${raw(x.requests)} 次请求 <b>·</b> ${x.total?(x.priced?money(x)+(x.priced<x.total?' *':''):'暂无单价'):name==='OpenCode'&&!r.options.source.includes(name)?'已接入，等待首条用量':'暂无用量'}</div></div>${scene(name)}</button>`;
 }).join('')}</div>`;
}
function segmented(action,choices,current,cls=''){
 return `<div class="seg ${cls}">${choices.map(([k,t])=>`<button data-action="${action}" data-value="${esc(k)}" class="${k===current?'on':''}" aria-pressed="${k===current}">${esc(t)}</button>`).join('')}</div>`;
}
function niceCeil(x){
 if(x<=0)return 4;
 const mag=Math.pow(10,Math.floor(Math.log10(x/4)));
 return Math.ceil(x/4/mag)*mag*4;
}
function trend(r){
 const mode=state.chart;
 const list=r.series;
 const values=list.map(v=>mode==='fresh'?v.total-(v.read||0):v[mode]||0);
 const max=niceCeil(Math.max(0,...values));
 const appsShown=mode==='total'?Object.keys(apps).filter(a=>r.apps.some(x=>x.key===a)):[];
 const unit=mode==='usd'?'USD':mode==='requests'?'请求数':mode==='fresh'?'已排除缓存读取 · Token':'Token';
 const digits=max<1?3:max<10?2:0;
 const fmt=v=>mode==='usd'?'$'+(v>=1000?short(v,false):+v.toFixed(digits)):v<1000?+v.toFixed(2):short(v);
 const interval=list.length>35?Math.ceil(list.length/8):list.length>15?Math.ceil(list.length/9):list.length>9?2:1;
 const grid=Array.from({length:5},(_,i)=>`<div class="grid-line" style="bottom:${i*25}%"><span>${fmt(max*i/4)}</span></div>`).join('');
 const bars=list.map((d,i)=>{
    const v=values[i],color=mode==='usd'?'#47bfae':'#7083ed';
    let parts=mode==='total'?appsShown.map(n=>[n,d.apps[n],design(n).color]):[[unit,v,color]];
    const fill=parts.filter(a=>a[1]>0).map(a=>`<i style="height:${100*a[1]/v}%;background:${a[2]}"></i>`).join('');
    const label=(i%interval===0)?d.label:'';
    const how=mode==='usd'?money(d):raw(v);
    return `<button class="bar-spot ${v>0?'':'zero'}" data-point="${i}" data-action="point" data-value="${i}" aria-label="${d.label} ${how} ${unit}" ${!v?'aria-disabled="true"':''}>
       <span class="bar-stack" style="height:${v?Math.max(.5,v/max*100):0}%">${fill}</span><small>${label}</small></button>`
 }).join('');
 return `<div class="panel chart-panel"><div class="section-title"><h2>用量趋势</h2>
 ${segmented('chart',[['total','Token'],['fresh','不含缓存读'],['usd','费用'],['requests','请求']],mode,'mini')}</div>
 <div class="legend">${mode==='total'?appsShown.map(n=>`<span>${dot(design(n).color)}${n}</span>`).join(''):'<span>'+dot(mode==='usd'?'#47bfae':'#7083ed')+unit+'</span>'}<em>${esc(r.start.replaceAll('-','/'))}${r.start===r.end?'':' – '+r.end.replaceAll('-','/')}</em></div>
 ${values.some(Boolean)?`<div class="plot"><div class="grid-base">${grid}<div class="bars ${list.length>35?'dense':''}">${bars}</div></div></div>`:empty(mode==='usd'&&r.totals.total?'当前记录暂无单价':'此范围没有用量记录',mode==='usd'?'可在设置中补充模型单价':'选择其他日期或应用查看')}</div>`;
}
function donut(r) {
 const t=r.totals,byCost=state.ring==='cost';
 const fresh=state.ring==='fresh';
 const parts=byCost?costParts(t):breakdown(t).filter(row=>!fresh||row[0]!=='缓存读取'),total=byCost?t.usd:fresh?t.total-(t.read||0):t.total;
 let start=0;
 const arc=parts.map(([name,value,color])=>{
   if(!value||!total)return '';
   const len=value*100/total,gap=len<1?0:Math.min(.32,len/8);
   const circle=`<circle cx="64" cy="64" r="54" fill="none" stroke="${color}" pathLength="100" stroke-dasharray="${Math.max(.004,len-gap)} ${100-len+gap}" stroke-dashoffset="${-start}" stroke-width="15"><title>${name} · ${byCost?usd(value,4):raw(value)} · ${pct(value,total,2)}</title></circle>`;
   start+=len;return circle
 }).join('');
 return `<div class="panel donut-panel"><div class="section-title"><h2>${byCost?'费用构成':'Token 构成'}${desc('各项互不重叠。普通输出中已扣除已知推理量。未提供拆分的输出整体计入普通输出。')}</h2>
 ${segmented('ring',[['token','Token'],['fresh','不含缓存读'],['cost','费用']],state.ring,'mini')}</div>
 <div class="donut-body"><div class="ring"><svg viewBox="0 0 128 128" role="img" aria-label="用量构成环形图"><circle cx="64" cy="64" r="54" fill="none" stroke="var(--soft)" stroke-width="15"/>${arc}</svg>
 <div><strong title="${byCost?money(t):raw(total)}">${byCost?(total>10000?'$'+short(total,false):money(t)):short(total)}</strong><span>${byCost?'估算 USD':fresh?'不含缓存读':'总 Token'}</span></div></div>
 <div class="parts">${parts.map(([n,v,c])=>`<div title="${n} · ${byCost?usd(v,6):raw(v)}"><span>${dot(c)}${n}</span><b>${byCost?usd(v):short(v||0)}</b><em>${pct(v,total)}</em></div>`).join('')}</div></div></div>`;
}
function pointTip(p){
 const dt=new Date(p.at);
 const t=state.report.unit;
 const name=t==='month'?p.label:t==='hour'?dateTime(p.at).slice(0,-3):isoDate(dt);
 return `<strong>${name}</strong><div>总用量 <b>${raw(p.total)}</b></div>
 ${Object.entries(p.apps).sort((a,b)=>b[1]-a[1]).map(([k,v])=>`<div><span>${dot(design(k).color)}${esc(k)}</span><b>${raw(v)}</b></div>`).join('')}
 <div>扣除缓存读取 <b>${raw(p.total-(p.read||0))}</b></div><div>请求 <b>${raw(p.requests)} 次</b></div><div>API 估算 <b>${money(p)}</b></div>`;
}
function heatmap(r){
 const max=Math.max(...r.heat.flat(),1);
 const days=['一','二','三','四','五','六','日'];
 return `<div class="panel"><div class="section-title"><h2>活跃时段</h2><div class="sub">${r.zone} · 按 Token 总量</div></div>
 <div class="heat-scroll"><div class="heat"><div></div>${Array.from({length:24},(_,i)=>`<span>${i%3===0?i+'时':''}</span>`).join('')}
 ${r.heat.map((row,i)=>`<label>周${days[i]}</label>${row.map((v,h)=>`<div class="cell" data-tip="周${days[i]} ${h}:00–${h}:59 · ${raw(v)} tokens" style="--percent:${v?Math.round(12+88*Math.sqrt(v/max)):0}%"></div>`).join('')}`).join('')}
 </div></div><div class="heat-key sub">较少 ${[0,15,36,70,100].map(p=>`<i class="cell" style="--percent:${p}%"></i>`).join('')} 较多</div></div>`;
}
