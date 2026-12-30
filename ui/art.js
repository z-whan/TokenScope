'use strict';
const strokes={
 grid:'<rect x="3" y="3" width="7" height="7" rx="1.4"/><rect x="14" y="3" width="7" height="7" rx="1.4"/><rect x="3" y="14" width="7" height="7" rx="1.4"/><rect x="14" y="14" width="7" height="7" rx="1.4"/>',
 chart:'<path d="M4 3v17h17M9 16V9m5 7V5m5 11v-4"/>',
 list:'<path d="M8 6h13M8 12h13M8 18h13M3 6h.4M3 12h.4M3 18h.4"/>',
 devices:'<rect x="2" y="4" width="17" height="12" rx="2"/><path d="M8 16v4m-4 0h8"/><rect x="15" y="9" width="7" height="12" rx="1.4" fill="var(--paper)"/><path d="M18 18h1"/>',
 desktop:'<rect x="2" y="4" width="20" height="13" rx="2"/><path d="M12 17v4m-5 0h10"/>',
 laptop:'<rect x="4" y="5" width="16" height="12" rx="2"/><path d="M2 19h20"/>',
 refresh:'<path d="M20 10a8 8 0 0 0-14-3L4 9m0-5v5h5m-5 5a8 8 0 0 0 14 3l2-2m0 5v-5h-5"/>',
 settings:'<circle cx="12" cy="12" r="3.2"/><path d="M9.4 4.5 10 2h4l.6 2.5 2 .9 2.3-1.1 2.8 3-1.3 2.1.6 2.1 2 1.2-1.1 3.8-2.6.2-1.4 1.6.2 2.6-3.7 1.5-1.7-2h-2.1l-1.8 2-3.6-1.6.3-2.6-1.4-1.6-2.5-.3-.8-4 2.2-1.1.6-2.1-1.1-2.3 3-2.7 2.1 1.2z" transform="translate(1.2 .8) scale(.9)"/>',
 filter:'<path d="M3 6h3m4 0h11M3 18h11m4 0h3M3 12h9m4 0h5"/><circle cx="8" cy="6" r="2"/><circle cx="16" cy="18" r="2"/><circle cx="14" cy="12" r="2"/>',
 calendar:'<rect x="3" y="5" width="18" height="16" rx="2.5"/><path d="M7 3v4m10-4v4M3 10h18M8 14h2m4 0h2m-8 3h2"/>',
 next:'<path d="m9 6 6 6-6 6"/>',prev:'<path d="m15 6-6 6 6 6"/>',down:'<path d="m6 9 6 6 6-6"/>',
 arrow:'<path d="M4 12h16m-6-6 6 6-6 6"/>',external:'<path d="M5 19 19 5M7 5h12v12"/>',
 close:'<path d="m6 6 12 12m0-12L6 18"/>', plus:'<path d="M5 12h14m-7-7v14"/>',
 coins:'<ellipse cx="10" cy="6" rx="7.5" ry="3"/><path d="M2.5 6v5c0 1.7 3 3 7.5 3M2.5 11v5c0 1.7 3 3 7 3"/><circle cx="16.5" cy="15.5" r="5.5"/>',
 token:'<path d="M12 2 2.8 7.2v9.6L12 22l9.2-5.2V7.2zM3 7.2l9 5.2 9-5.2M12 12.4V22M7.5 4.6l9 5.2"/>',
 cache:'<ellipse cx="12" cy="5" rx="8" ry="3"/><path d="M4 5v7c0 4 16 4 16 0V5M4 12v7c0 4 16 4 16 0v-7"/>',
 dollar:'<circle cx="12" cy="12" r="9.5"/><path d="M15 8.6c-2-1.5-6.2-1.1-6.2 1 0 3.2 6.4 1.5 6.4 4.7 0 2.5-4.5 2.8-6.7 1.1M12 6v12"/>',
 pulse:'<path d="M2 12h5l3-8 4 16 3-8h5"/>',
 info:'<circle cx="12" cy="12" r="9"/><path d="M12 16v-5M12 8h.01"/>',
 clock:'<circle cx="12" cy="12" r="9"/><path d="M12 6v6l3.7 2"/>',
 folder:'<path d="M3 7a2 2 0 0 1 2-2h5l3 3h6a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>',
 download:'<path d="M12 3v12m-5-5 5 5 5-5M4 16v4h16v-4"/>',
 search:'<circle cx="10.5" cy="10.5" r="7"/><path d="m16 16 5 5"/>',
 copy:'<rect x="8" y="8" width="13" height="13" rx="2"/><path d="M15 5V3H3v12h2"/>',
 check:'<path d="m4 12 5 5L20 6"/>', link:'<path d="m10 14 4-4M9 7l3-3a5 5 0 0 1 7 7l-3 3m-1 3-3 3a5 5 0 0 1-7-7l3-3"/>',
 shield:'<path d="m12 2 8 3v6c0 5.5-4.1 9-8 11-3.9-2-8-5.5-8-11V5zM8 12l3 3 5-6"/>',
 edit:'<path d="m4 16 12-12 4 4-12 12-5 1zM14 6l4 4"/>',
 watch:'<path d="M3 4h18v16H3zM3 9h18m-12 0v11"/>',
 power:'<path d="M12 2v10m-6-7a9 9 0 1 0 12 0"/>',
 sun:'<circle cx="12" cy="12" r="4"/><path d="M12 2v2m0 16v2M2 12h2m16 0h2M5 5l1.5 1.5m11 11L19 19M5 19l1.5-1.5m11-11L19 5"/>'
};
function icon(name,size=18){
 return '<svg class="ic" aria-hidden="true" width="'+size+'" height="'+size+'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">'+(strokes[name]||strokes.token)+'</svg>';
}
const apps={
 'Codex':{tag:'codex',company:'OpenAI',color:'#4668eb',mascot:'Codex 小机器人'},
 'Claude Code':{tag:'claude',company:'Anthropic',color:'#ed8454',mascot:'Clawd 小螃蟹'},
 'Antigravity':{tag:'gemini',company:'Google',color:'#9570e6',mascot:'Gemini 星星'},
 'Gemini CLI':{tag:'gemini',company:'Google',color:'#15a99b',mascot:'Gemini 星星'},
 'OpenCode':{tag:'oc',company:'OpenCode',color:'#566885',mascot:'终端小助手'},
 'API':{tag:'api',company:'API',color:'#cd6798',mascot:'API 小助手'}
};
function design(name){return name==='DeepSeek'?{tag:'whale',color:'#416df0',mascot:'DeepSeek 小蓝鲸'}:apps[name]||apps.API}
function modelArt(app,model,size){return mascot(/(^|\/)deepseek[-.]/i.test(model||'')?'DeepSeek':app,size)}
// Original, static SVG pixel glyphs. Each is drawn on the same 36-unit grid.
const sprites={
 whale:`<path fill="#224caf" d="M2 16h2v-3h3v-2h5V9h8v2h4v3h3v3h2v-5h-2V7h4v2h2V7h3v6h-2v4h-2v5h-3v3h-3v2h-6v2h-8v-2H7v-2H4v-4H2z"/>
 <path fill="#4889ff" d="M3 16h3v-3h5v-2h9v1h3v3h3v3h4v-7h-2V8h2v2h3V9h2v3h-2v4h-2v5h-3v2h-4v2h-6v2h-7v-2H6v-3H3z"/>
 <path fill="#caf3ff" d="M4 21h5v2h7v-2h3v3h-2v2h-6v-1H7v-1H5zM10 7V4H7V2h4v2h2v3zm5-2V3h2V1h3v2h-2v2z"/>
 <path fill="#162f68" d="M8 16h3v4H8zM17 16h3v4h-3z"/><path fill="#8ac9ff" d="M18 22h4v2h2v3h-5v-2h-1zM6 13h5v2H6z"/>`,
 codex:`<path fill="#294aa5" d="M13 4h10v1h4v2h2v3h2v5h2v9h-3v3h-3v3h-2v3h-7v-4h-3v4H8v-3h1v-4H6v-3H3v-9h2v-4h2V7h2V5h4z"/>
 <path fill="#669bff" d="M13 5h10v1h4v2h1v3h2v11h-3v4h-3v5h-5v-4h-5v4h-4v-6H8v-3H6V11h2V8h2V6h3z"/>
 <path fill="#a5d4ff" d="M13 5h9v1h3v1H12v1h-2v2H8V8h2V6h3zM6 12h2v7H6zM4 15h2v6H4zM30 16h2v5h-2z"/>
 <path fill="#4476ef" d="M26 8h2v3h2v11h-3v4h-3v5h-5v-2h3v-4h2v-3h2zM10 25h4v3h-4z"/>
 <path fill="#263c82" d="M10 11h14v1h2v2h1v6h-1v2h-2v1H10v-1H8v-2H7v-6h1v-2h2z"/>
 <path fill="#142957" d="M10 12h14v1h1v2h1v4h-1v2h-2v1H10v-1H9v-2H8v-4h1v-2h1z"/>
 <path fill="#d1fcff" d="M12 14h2v1h1v1h1v2h-1v1h-1v1h-2v-2h1v-2h-1zM18 18h5v2h-5z"/>
 <path fill="#c8e7ff" d="M13 24h6v1h-6z"/>`,
 claude:`<path fill="#bc563d" d="M6 9h24v7h4v8h-4v3h-2v5h-4v-5h-2v5h-4v-5h-3v5h-4v-5h-1v5H6v-8H2v-8h4z"/>
 <path fill="#ed8158" d="M6 8h23v8h4v7h-4v3h-2v5h-3v-5h-3v5h-3v-5h-4v5h-3v-5H9v5H6v-8H2v-7h4z"/>
 <path fill="#fcaa7d" d="M6 8h22v1H7v6H6zM2 16h4v1H2z"/>
 <path fill="#dc6947" d="M27 10h2v6h4v7h-4v3h-3v-2h1zM6 24h21v2H6z"/>
 <path fill="#372849" d="M10 14h3v6h-3zM22 14h3v6h-3z"/>`,
 gemini:`<path fill="#7162dd" d="M17 2h3v4h1v3h2v3h3v2h3v1h5v4h-5v2h-3v2h-3v2h-2v4h-1v4h-4v-4h-1v-3h-2v-3h-3v-2H7v-1H2v-4h4v-1h4v-2h3v-3h2V7h1V4h1z"/>
 <path fill="#9385fa" d="M17 4h2v3h1v3h2v3h3v2h4v1h3v2h-4v2h-3v2h-3v2h-2v4h-1v3h-2v-3h-1v-3h-2v-3h-3v-2H8v-1H4v-2h3v-1h4v-2h3v-3h2V8h1z"/>
 <path fill="#6da1ff" d="M16 9h4v2h2v2h3v2h4v1h3v2h-4v2h-4v2H11v-2H8v-1H4v-2h3v-1h4v-2h3v-3h2z"/>
 <path fill="#f58da8" d="M17 4h2v3h1v3h2v3h-2v-2h-4V8h1z"/>
 <path fill="#ffc67a" d="M14 12h2v2h-2v2h-3v2H7v1H4v-2h3v-1h4v-2h3z"/>
 <path fill="#6adbc8" d="M22 21h3v1h-3v2h-2v4h-1v3h-2v-3h1v-3h2v-2h2z"/>
 <path fill="#d7e1ff" d="M16 12h3v1h-3zM13 14h2v1h-2z"/>
 <path fill="#273267" d="M13 16h2v4h-2zM21 16h2v4h-2zM17 20h2v1h-2z"/>
 <path fill="#fca189" d="M28 5h2v2h2v2h-2v2h-2V9h-2V7h2z"/>
 <path fill="#ad83f7" d="M5 24h2v2h2v2H7v2H5v-2H3v-2h2z"/>`,
 oc:`<path fill="#323f64" d="M4 6h28v22h-6v4h-6v-4h-6v4H8v-4H4z"/><path fill="#a0bcdb" d="M6 8h24v18H6z"/><path fill="#263254" d="M8 10h19v13H8z"/><path fill="white" d="M12 14h2v5h-2zM20 14h2v5h-2z"/>`,
 api:`<path fill="#ae497f" d="M17 3h3v5h8v3h3v4h3v9h-3v4h-5v4h-4v-4h-8v4h-4v-4H6v-4H3v-9h3v-4h3V8h8z"/><path fill="#f39acd" d="M10 10h17v3h2v13H8V13h2z"/><path fill="#462752" d="M12 15h3v5h-3zM22 15h3v5h-3zM17 22h3v1h-3z"/>`
};
function mascot(name,size=32){
 const a=design(name);
 return '<svg role="img" aria-label="'+a.mascot+'" class="sprite '+a.tag+'" width="'+size+'" height="'+size+'" viewBox="0 0 36 36" shape-rendering="crispEdges">'+sprites[a.tag]+'</svg>';
}
function scene(name) {
 return `<div class="scene"><svg viewBox="0 0 160 116" aria-hidden="true" preserveAspectRatio="xMaxYMax meet" shape-rendering="crispEdges"><g fill="currentColor" opacity=".23"><path d="M10 50h4v-4h3v4h4v3h-4v4h-3v-4h-4zM130 23h3v-3h3v3h3v3h-3v3h-3v-3h-3zM50 18h4v4h-4zM141 77h4v4h-4zM40 71h3v3h-3z"/><path opacity=".55" d="M10 95h10v-7h23v7h10v10h25v11H10zM112 83h14v-9h8v10h10V67h10v-8h6v57h-48z"/></g><path fill="currentColor" opacity=".12" d="M0 105h18v-5h12v5h29v-3h62v-5h22v-8h17v27H0z"/><path fill="currentColor" opacity=".22" d="M67 96h47v2h9v3h-8v2H66v-2h-8v-3h9z"/></svg>`+mascot(name,86)+'</div>'
}
