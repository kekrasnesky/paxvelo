"use strict";
const $=s=>document.querySelector(s), C=$('#game'), sin=Math.sin, cos=Math.cos, round=Math.round, clamp=(x,a,b)=>Math.max(a,Math.min(b,x));

const sun='#ffdb34',cloud='#fff',red='#ff3939';
let renderer,renderStage;
// Visual effects queued by the race: contact sparks, prime confetti and camera shake.
const effects=[];let shake=0;
function resizeStage(){
 if(!renderer)return;
 renderer.setPixelRatio(Math.min(2,window.devicePixelRatio||1));
 renderer.setSize(innerWidth,innerHeight,false);
}
// Grade colours: blue descents, then green, yellow, orange and red climbs.
function gradeColor(g){return g< -.02?'#6ec8ff':g<.02?'#8ef59b':g<.05?'#ffe14a':g<.08?'#ff9a3a':'#ff4d4d'}
function paint(){
 if(!renderStage && typeof THREE!=='undefined'){
  renderer=new THREE.WebGLRenderer({canvas:C,antialias:true,alpha:true});
  renderer.toneMapping=THREE.ACESFilmicToneMapping;renderer.toneMappingExposure=1.08;
  resizeStage();renderStage=makeStage(renderer)
 }
 if(renderStage)renderStage();
 const d=player.d,p=player,g=stage(d)[2];
 function update(id,value){let el=$(id);if(el.textContent!==String(value))el.textContent=value}
 drawRoute(d);update('#clubClock',format(player.done||Math.max(0,clock)));update('#town',street(d));update('#left',Math.max(0,round(finish-d))+' m left');
 const pack=sorted(),place=pack.indexOf(p);
 update('#pos',clock<0?'–':places[place]);
 $('#track i').style.width=d/finish*100+'%';
 document.querySelectorAll('#track b').forEach((b,i)=>{b.style.left='calc('+rows[i].d/finish*100+'% - 3px)';b.style.zIndex=i===chosen?1:0;b.style.outline=i===chosen?'1px solid white':'none'});
 // Freshness is the share of W′ left.
 $('#fuel i').style.width=100*p.fresh+'%';$('#fuel i').style.background=p.fresh<.2?'#ff5a42':p.fresh<.5?'#ffb13a':'#5bf8bf';
 let el=$('#mph'),value=(p.v*mphPerMps).toFixed(1);
 if(el.dataset.v!==value){el.innerHTML=value+' <small>MPH</small>';el.dataset.v=value}
 update('#rpm',round(p.cadence)+' RPM');
 update('#slope',(g>0?'+':'')+(100*g).toFixed(1)+'%');$('#slope').style.color=gradeColor(g);
 update('#timeRoad',format(Math.max(0,clock)));
 update('#nearby',pack.map(r=>r===p?'● YOU':r.name+'   '+(r.d>d?'+':'')+round(r.d-d)+' m').join('\n'));
 const lead=p.wheel>=0?rows[p.wheel]:null,charge=clamp(p.onWheel/6,0,1);
 $('#smog').style.opacity=Math.min(.62,p.cough/2.2*.62).toFixed(2);
 update('#draft',p.cracked?'CRACKED · RECOVERING IN Z2':p.burn>9&&p.sprinting?'LEGS FADING · EASE OFF OR CRACK':p.boxed?'BOXED IN · PULL OUT TO SPRINT':p.sling>0?'SLINGSHOT!':lead?(charge>.33&&!p.sprinting?'SLINGSHOT READY · PULL OUT':'DRAFTING '+lead.name.toUpperCase())+'  ·  '+round(100*p.shelter)+'% LESS DRAG':'');
 $('#draft').style.setProperty('--charge',(p.sling>0?100:charge*100)+'%');
 const z=zone(p.avg/p.cp);
 update('#mode',p.cracked?'CRACKED':p.sprinting?'SPRINT · '+z[1]:z[1]+' · '+z[2]);$('#mode').style.color=p.cracked?'#ff4d4d':z[3];
 update('#percent','FRESH '+round(100*p.fresh)+'%');
 const sitter=rows.find(r=>r!==p&&!r.done&&r.draft&&r.wheel===p.id&&r.shelter>.1);
 update('#wheelOn',sitter&&clock>0?'▼ '+sitter.name.toUpperCase()+' ON YOUR WHEEL':'');
 update('#notice',clock<0?Math.ceil(-clock):clock<until?banner:d>finish-100?'FINAL 100 m!':'')
}
