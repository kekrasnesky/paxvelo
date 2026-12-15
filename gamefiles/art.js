"use strict";
const $=s=>document.querySelector(s), C=$('#game'), sin=Math.sin, cos=Math.cos, round=Math.round, clamp=(x,a,b)=>Math.max(a,Math.min(b,x));

const sun='#ffdb34',cloud='#fff',red='#ff3939';
let renderer,renderStage;
function resizeStage(){
 if(!renderer)return;
 renderer.setPixelRatio(Math.min(2,window.devicePixelRatio||1));
 renderer.setSize(innerWidth,innerHeight,false);
}
function paint(){
 if(!renderStage && typeof THREE!=='undefined'){
  renderer=new THREE.WebGLRenderer({canvas:C,antialias:true,alpha:true});
  resizeStage();renderStage=makeStage(renderer)
 }
 if(renderStage)renderStage();
 const d=player.d;
 let p=player,st=stage(d);
 function update(id,value){let el=$(id);if(el.textContent!==String(value))el.textContent=value}
 drawRoute(d);update('#clubClock',format(player.done||Math.max(0,clock)));update('#town',street(d));update('#left',Math.max(0,round(finish-d))+' m left');const pack=sorted(),place=pack.indexOf(p);
 update('#pos',clock<0?'–':places[place]);
 let rival=place===0?pack[1]:pack[0],distance=Math.abs(round(rival.d-d));
 update('#gap',clock<3||distance<4||clock<until||d>finish-100?'':rival.name.toUpperCase()+'  •  '+(rival.done?'FINISHED':distance+' m '+(place===0?'BEHIND':'AHEAD')));
 $('#track i').style.width=d/finish*100+'%';
 document.querySelectorAll('#track b').forEach((b,i)=>{b.style.left='calc('+rows[i].d/finish*100+'% - 3px)';b.style.zIndex=i===chosen?1:0;b.style.outline=i===chosen?'1px solid white':'none'});
 $('#fuel i').style.width=p.energy+'%';$('#fuel i').style.background=p.energy<20?'#ff5a42':p.draft?'#54e9db':'#ffda32';
 for(let [id,value,unit] of [['#mph',(p.v*mphPerMps).toFixed(1),'MPH'],['#grade',(st[2]>0?'+':'')+(st[2]*100).toFixed(1)+'%','GRADE']]){
 let el=$(id);if(el.dataset.v!==String(value)){el.innerHTML=value+' <small>'+unit+'</small>';el.dataset.v=value}
 }

 if(roadMode){
  update('#rpm',round(p.cadence)+' RPM');
  update('#slope',(st[2]>0?'+':'')+(100*st[2]).toFixed(1)+'%');
  update('#timeRoad',format(Math.max(0,clock)));
  update('#nearby',pack.map(r=>r===p?'● YOU':r.name+'   '+(r.d>d?'+':'')+round(r.d-d)+' m').join('\n'));
  update('#draft',p.draft?'DRAFT  ·  '+(rows[p.wheel].d-p.d).toFixed(1)+' m':'');
  update('#mode',p.sprinting?'SPRINT':p.locked||p.energy<4?'EASE OFF':p.draft?'SHELTERED':['','RECOVERY','ENDURANCE','TEMPO','HARD','ATTACK'][effort]);
  update('#percent',round(p.energy)+'%');
  update('#effects','');
  update('#notice',clock<0?Math.ceil(-clock):clock<until?banner:d>finish-100?'FINAL 100 m!':'');
  return
 }
 const it=items[p.item],btn=$('#use');
 btn.disabled=!it;
 update('#itemName',it?it.name:'? BAG');update('#itemHint',it?'Use · E':'Empty');
 if(it)btn.style.setProperty('--item',it.color);
 const fx=[];
 if(p.pool)fx.push('SHIELD');else if(clean)fx.push('CLEAN '+clean+'/3');
 for(const k of ['gel','tow','socks','bakery'])if(p[k]>0)fx.push(k.toUpperCase()+' '+Math.ceil(p[k])+'s');
 update('#effects',fx.join(' • '));
 update('#draft',p.sling?'SLINGSHOT!':p.draft?p.charge>=1?'READY · CHANGE LANES':'DRAFT  '+round(100*p.charge)+'%':'');
 $('#draft').style.setProperty('--charge',(p.sling?100:p.charge*100)+'%');
 update('#mode',p.bakery?'DONUT BREAK':p.fumble?'WOBBLING':p.locked?'RECOVERING':p.sprinting?'SPRINTING':p.draft?'ON '+rows[p.wheel].name.toUpperCase()+'’S WHEEL':p.id===1&&st[2]>.02&&!keys.ease?'GABE • CLIMBING':keys.ease?'EASING':'ENERGY');
 update('#percent',round(p.energy)+'%');
 update('#notice',clock<0?Math.ceil(-clock):clock<until?banner:d>finish-100?'FINAL 100 m!':clock<4?'MOVE UP OR DOWN TO DRAFT':'')
}
