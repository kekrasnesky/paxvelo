"use strict";
const roster=[
 {name:'Tim',role:'All-rounder',pace:10.25,kick:3.75,climb:77,tank:1.07,accent:'#81dcff',sky:'#2575d1',helmet:'#f5f6e9',tip:'Tim is steady on every road. Build a lead before the final sprint.'},
 {name:'Gabe',role:'Climber',pace:9.94,kick:4.6,climb:59,tank:1.45,accent:'#60f6cc',sky:'#009c9f',helmet:'#d7e9ff',tip:'Gabe gets an extra kick on climbs and burns less energy sprinting uphill. Attack uphill and hide from the wind on the flats.'},
 {name:'Mike',role:'Time trialist',pace:10.68,kick:4.45,climb:87,tank:1,accent:'#ffb75a',sky:'#eb6634',helmet:'#292a36',tip:'Mike excels at time trials. Hammer the flats and save a little for the climbs.'},
 {name:'Karl',role:'Sprinter',pace:10.32,kick:6.35,climb:83,tank:.72,accent:'#d5acff',sky:'#8654df',helmet:'#fffef8',tip:'Karl’s blue Factor Ostro VAM and aero tuck make him hard to catch. Save a full tank for the last 100 meters.'}
];
let raf,chosen=0,state='menu',audioCtx,muted=false,rows=[],player,clock=0,events=[],banner='',until=0,last=0,freeze=false,bursts=[],timeStart=0;
const race=$('#race'), menu=$('main'), notice=$('#notice'),header=$('header'), places=['1st','2nd','3rd','4th'];
// Short exchanges run on the race clock. Pausing also freezes the punchline.
let radio;
let bike=0, primes=[], clean=0;
const bikes=['Road bike','Gravel bike','Mountain bike'];
const bikeIcons=['road','gravel','mtb'];
const gates=[{at:250,name:'Trinity KOM'},{at:780,name:'MD 5 sprint'}];
let roadMode=true,effort=3;
function changeEffort(delta){
 effort=clamp(effort+delta,1,5);
 $('#effortLevel').textContent=effort+'/5';
}
function setMode(road){
 roadMode=road;
 race.classList.toggle('roadRace',road);
 $('#roadChoice').setAttribute('aria-pressed',road);
 $('#arcadeChoice').setAttribute('aria-pressed',!road);
 $('#roadGuide').hidden=!road;$('#arcadeGuide').hidden=road;
 $('#prev').setAttribute('aria-label',road?'Move left':'Move up');
 $('#next').setAttribute('aria-label',road?'Move right':'Move down');
 $('#pauseGuide').textContent=road?'Steer with ← →. Set effort with ↑ ↓. Hold Space to sprint.':'Steer with ↑ ↓. Hold Space to sprint or S to recover. Press E to use an item.';
 $('#mtbNote').textContent=road?'Recover faster when drafting.':'Start with a shield. Recover energy faster in the draft.';
 bestLabel()
}
$('#roadChoice').onclick=()=>setMode(true);
$('#arcadeChoice').onclick=()=>setMode(false);
$('#harder').onclick=()=>changeEffort(1);
$('#softer').onclick=()=>changeEffort(-1);
function recordKey(){return (roadMode?'tnr-road-':'tnr-v2-')+bike+'-'+chosen}
function bestLabel(){
 let best=0;
 try{best=Number(localStorage.getItem(recordKey()))}catch{}
 $('#pb').textContent=best?'Best '+format(best):'';
}
function configure(b){
 bike=b;
 $('#bikeName').textContent=bikes[bike];
 $('#bikeIcon').setAttribute('href','#bike-'+bikeIcons[bike]);
 document.querySelectorAll('.bikeOpt').forEach((el,i)=>el.setAttribute('aria-pressed',i===bike));
 bestLabel()
}
$('#bikePick').onclick=()=>$('#bikes').showModal();
$('#closeBike').onclick=()=>$('#bikes').close();
document.querySelectorAll('.bikeOpt').forEach((el,i)=>el.onclick=()=>{
 configure(i);$('#bikes').close();beep(520,.12,'triangle',780)
});
configure(bike);setMode(true);
function splitCheck(previous){
 gates.forEach(({at,name},i)=>{
  if(previous<at-55&&player.d>=at-55)say(name.toUpperCase()+' • 55 M',1.65);
  if(primes[i]===undefined){
   const crossed=rows.filter(r=>r.d>=at);
   if(crossed.length){
    const winner=crossed.sort((a,b)=>(b.d-at)/b.v-(a.d-at)/a.v)[0];
    primes[i]=winner.id;
    winner.energy=Math.min(100,winner.energy+25);
    $('#split'+i).className=winner===player?'won':'';
    if(winner===player){beep(590,.45,'triangle',1450,.11);scatter('+');say(name.toUpperCase()+' WON! +25 ENERGY',2)}
    else say(winner.name.toUpperCase()+' TAKES THE '+name.toUpperCase(),1.8)
   }
  }
 })
}
function clearHazard(){
 clean++;
 if(clean<3)return;
 clean=0;
 if(!player.pool){
  player.pool=1;
  say('3 CLEAN PASSES • SHIELD!',1.45);
  beep(390,.34,'triangle',1040,.09)
 }else{
  player.energy=Math.min(100,player.energy+12);
  say('3 CLEAN PASSES • +12 ENERGY',1.3)
 }
}

function resetRadio(){
 radio={next:1.2,until:0,opening:true,draftJoke:false,answer:false,targets:[],used:new Set(),incident:null};
 $('#chat').hidden=true
}
function talk(id,line,delay=7){
 const card=$('#chat');
 card.hidden=false;
 $('#headshot').className='portrait p'+id;
 $('#speaker').textContent=rows[id].name;
 $('#quip').textContent=line;
 card.style.setProperty('--speaker',rows[id].accent);
 radio.until=clock+3.65;radio.next=clock+Math.max(delay,8.5);
 if(id===0)beep(365,.1,'triangle',525,.045);
 if(id===2)beep(225,.12,'triangle',150,.05)
}
function roast(target,lines,delay){
 const fresh=lines.filter(s=>!radio.used.has(s));
 if(!fresh.length)return false;
 const line=fresh[Math.floor(Math.random()*fresh.length)];
 radio.used.add(line);radio.targets.push(target);talk(0,line,delay);return true
}
function banter(){
 const [tim,gabe,mike,karl]=rows;
 if(clock>=radio.until||player.d>=finish-100||clock<until||events.some(o=>o.live&&warnings[o.type]&&o.d>player.d&&approach(o,player)<warningLead))$('#chat').hidden=true;
 if(player.d>=finish-140||clock<radio.until||clock<until||events.some(o=>o.live&&warnings[o.type]&&o.d>player.d&&approach(o,player)<warningLead))return;
 // Mike can actually be sitting on Karl's wheel, even when either is the player.
 const onKarl=mike.wheel===3&&mike.draft;
 if(onKarl&&!radio.draftJoke&&clock>=1){
  radio.draftJoke=true;radio.answer=true;
  talk(2,'Karl, I’m IN YOUR DRAFT and I’m still getting dropped!',4.7);
  return
 }
 if(clock<radio.next)return;
 if(radio.answer){
  radio.answer=false;
  roast(2,['Mike, tuck your damn knees in. You’re drafting both mailboxes.',
   'Mike, you’re six foot five. Half of you is still in the wind.',
   'Mike, the top two feet of you are doing a solo time trial.'],6);
  return
 }
 if(radio.opening){
  radio.opening=false;
  roast(3,['Karl, if you get any lower you’re gonna lick the damn tire.',
    'Karl, I’ve seen wider drafts behind a fishing rod.',
    'Karl, sit up. I’m trying to draft something bigger than a zip tie.'],6);
  return
 }
 if(!radio.draftJoke&&clock>25){
  radio.draftJoke=true;radio.answer=true;
  talk(2,'Last time I drafted Karl I got a better tow from a passing seagull.',4.7);
  return
 }
 const grade=stage(gabe.d)[2];
 if(grade>.02&&!radio.used.has(street(gabe.d))){
  radio.used.add(street(gabe.d));
  if(!radio.targets.includes(1)||Math.random()<.7){
   roast(1,['Gabe, get your skinny ass back here. We’re still on the first hill!',
    'Gabe, this is TNR, not the queen stage of the Tour!',
    'Gabe, did you drop us or did a gust of wind just take you?',
    'Gabe, wait up! Mike’s filing a complaint with gravity.']);
  }else talk(1,'Regroup at the top? Or are we saving that for the shop ride?');
  return
 }
 if(!radio.targets.includes(1)){
  roast(1,['Gabe, put a brick in your pocket. Give us a chance on the next hill.']);return
 }
 const crash=radio.incident;
 if(crash&&clock-crash.at<5){
  radio.incident=null;
  if(roast(crash.id,[crash.id===0?'I meant to do that. Shut up.':rows[crash.id].name+', '+({c:'you just got dropped by a side dish.',t:'did you get his number or just the exhaust?',p:'that was a crosswalk, not a sprint line.',s:'you just got dropped by a rental.',k:'you got dropped by a skateboard.',b:'that horse is on flat pedals, buddy.'})[crash.type]]))return
 }
 if(onKarl&&!radio.used.has('again')){
  radio.used.add('again');talk(2,'Where’s the draft, Karl? Buddy, could you at least unzip your jersey?');return
 }
 const passenger=rows.find(r=>r.wheel===0&&r.draft);
 if(passenger&&roast(passenger.id,[passenger.name+', you taking a pull or saving it for Thursday?']))return;
 if(tim.draft&&tim.wheel>=0&&roast(tim.wheel,[rows[tim.wheel].name+', lovely draft. Terrible view.']))return;
 const lines=[
  [2,'Mike, quit staring at your bars. The buggy’s coming around you.'],
  [3,'Karl, did the Factor come with legs or were those extra?'],
  [1,'Gabe, is there a pastry shop at the summit or something?'],
  [2,'Mike, you’re a hell of a windbreak. Get your ass up front.'],
  [3,'Karl, save some sprint for the coffee line at Old Line.'],
  [1,'Gabe, eat a damn sandwich. Your shadow just passed you.'],
  [2,'Mike, that gear could tow the whole Pax River fleet.'],
  [3,'Karl, does that blue bike come in adult sizes?']
 ].filter(([id,line])=>!radio.used.has(line)&&id!==radio.targets.at(-1));
 if(lines.length){const [target,line]=lines[Math.floor(Math.random()*lines.length)];roast(target,[line],9)}
}

function say(s,d=1.75){banner=s;until=clock+d}
function select(i){
 chosen=(i+4)%4;bestLabel();
 document.querySelectorAll('.card').forEach((b,j)=>b.setAttribute('aria-pressed',chosen===j));
 $('#advice').innerHTML='<strong>'+roster[chosen].name+'</strong> · '+roster[chosen].tip;
 $('#tip').textContent=roster[chosen].tip
}
roster.forEach((r,i)=>{
 let b=document.createElement('button');b.className='card';b.style.cssText='--accent:'+r.accent+';--sky:'+r.sky+';--zoom:'+([1,.94,1.07,.99][i]);b.title=r.tip;
 b.innerHTML='<span class="face"><span class="portrait p'+i+'"></span></span><span class="tick"><svg viewBox="0 0 24 24"><path d="M3 12l6 6L21 6" fill="none" stroke="currentColor" stroke-width="4"/></svg></span><span class="bio"><span class="name">'+r.name.toUpperCase()+'</span><span class="role">'+r.role+'</span></span>';
 b.onclick=()=>{select(i);beep(420+i*90,.09)};$('#roster').append(b);
 let marker=document.createElement('b');marker.style.background=r.accent;$('#track').append(marker)
});
select(0);
function beep(f,d=.14,type='square',end=f,gain=.04){
 if(muted)return;
 try{
 audioCtx??=new (window.AudioContext||window.webkitAudioContext)();
 if(audioCtx.state=='suspended')audioCtx.resume();
 let o=audioCtx.createOscillator(),v=audioCtx.createGain(),t=audioCtx.currentTime;o.type=type;o.frequency.value=f;o.frequency.exponentialRampToValueAtTime(end,t+d);v.gain.setValueAtTime(gain,t);v.gain.exponentialRampToValueAtTime(.0001,t+d);o.connect(v).connect(audioCtx.destination);o.start();o.stop(t+d)
 }catch{}
}
function soundButtons(){document.querySelectorAll('button.sound:not(#pause)').forEach(b=>{b.innerHTML='<svg><use href="#'+(muted?'off':'sound')+'"/></svg>';b.setAttribute('aria-label',muted?'Turn sound on':'Mute sound');b.onclick=()=>{muted=!muted;wind();soundButtons();beep(750)}})}
soundButtons();
function resize(){
 if(innerWidth<16||innerHeight<16)return;
 resizeStage();
 if(state!=='menu'&&player)paint()
}
window.addEventListener('resize',resize);resize();
const keys={boost:false,ease:false};
function release(){for(let k in keys){keys[k]=false;$('#'+k).classList.remove('pressed')}}
let finishFrames=[],windGain;
function wind(){
 if(!audioCtx)return;
 if(!windGain){
  const buffer=audioCtx.createBuffer(1,audioCtx.sampleRate,audioCtx.sampleRate);
  const samples=buffer.getChannelData(0);
  let value=0;
  for(let i=0;i<samples.length;i++)samples[i]=value=.91*value+.09*(2*Math.random()-1);
  const loop=audioCtx.createBufferSource();loop.buffer=buffer;loop.loop=true;
  windGain=audioCtx.createGain();windGain.gain.value=0;
  loop.connect(windGain).connect(audioCtx.destination);loop.start()
 }
 const level=state==='running'&&!muted?.19*(player.v/maxSpeed)**2*(1+player.attack):0;
 windGain.gain.setTargetAtTime(level,audioCtx.currentTime,.15)
}
function start(){
 finishFrames=[];effort=3;changeEffort(0);
 document.querySelectorAll('dialog[open]').forEach(d=>d.close());document.activeElement?.blur();menu.hidden=header.hidden=true;race.hidden=false;release();
 state='running';clock=-3;until=0;banner='';bursts=[];let lane=0;
 rows=roster.map((r,i)=>{
 let l=i===chosen?1:[0,2,3][lane++];
 return {...r,id:i,lane:l,x:l,lateral:0,follow:l,d:0,v:0,energy:100,phase:i*2,attack:0,tuck:0,cadence:0,contact:0,lean:0,throwBike:0,salute:0,done:0,fumble:0,hits:0,feeds:0,target:0,thinking:0,locked:false,draft:false,charge:0,sling:0,launches:0,draftSeconds:0,
  item:null,lastItem:null,used:0,pool:0,gel:0,tow:0,socks:0,bakery:0,immune:0,chasing:0,wheel:-1,onWheel:0,punch:0,recover:0,hillStart:-1}
 });
 player=rows[chosen];resetRadio();
 primes=[];clean=0;
 for(let i=0;i<2;i++)$('#split'+i).className='';
 if(!roadMode&&bike===2)player.pool=1;
 for(const r of rows){

  if(r===player&&bike===2)r.pace-=.23;
  if(r===player&&bike===1)r.kick-=.55;
  if(r===player&&bike===2)r.kick-=.85
 }

 events=roadMode?[]:traffic();
 // Two feed bags per stop let multiple lanes compete for a power-up.
 for(let z=46;!roadMode&&z<finish-40;z+=166){
  let lane=Math.floor(Math.random()*4);
  for(let k of [lane,(lane+2)%4])events.push({type:'?',lane:k,home:k,age:0,z,d:z,speed:0,live:false,seen:new Set()})
 }
 events.sort((a,b)=>a.z-b.z);
 beep(350);last=performance.now();paint();raf=requestAnimationFrame(frame)
}
function home(){state='menu';document.querySelectorAll('dialog[open]').forEach(d=>d.close());race.hidden=true;menu.hidden=header.hidden=false;release();bestLabel();window.scrollTo(0,0)}
function pause(){if(state!=='running')return;state='paused';wind();cancelAnimationFrame(raf);release();$('#break').showModal()}
function resume(){if(state!=='paused')return;$('#break').close();state='running';last=performance.now();raf=requestAnimationFrame(frame)}
$('#help').onclick=()=>$('#guide').showModal();$('#ready').onclick=()=>$('#guide').close();$('#pause').onclick=pause;$('#resume').onclick=resume;$('#start').onclick=start;
document.querySelectorAll('.home').forEach(b=>b.onclick=home);document.querySelectorAll('.retry').forEach(b=>b.onclick=start);
$('#break').oncancel=e=>{e.preventDefault();resume()};$('#results').oncancel=e=>{e.preventDefault();home()};
function steer(n){if(state!=='running')return;player.lane=clamp(player.lane+n,0,3);beep(230,.06,'triangle',310)}
function hold(k,v){keys[k]=v;$('#'+k).classList.toggle('pressed',v)}
for(let k of ['prev','next','boost','ease']){
 let b=$('#'+k);b.onpointerdown=e=>{e.preventDefault();b.setPointerCapture(e.pointerId);if(k in keys)hold(k,true);else steer(k==='prev'?-1:1)};
 b.onpointerup=b.onlostpointercapture=b.onpointercancel=()=>{if(k in keys)hold(k,false)};
 b.oncontextmenu=e=>e.preventDefault()
}
document.addEventListener('keydown',e=>{
 if(e.metaKey||e.altKey||e.ctrlKey)return;
 let k=e.code;
 if(state==='paused'&&k==='KeyP'){resume();return}
 if($('dialog[open]'))return;
 let n=['ArrowLeft','KeyA'].includes(k)?-1:['ArrowRight','KeyD'].includes(k)?1:0;
 if(state==='menu'){
 if(n){e.preventDefault();select(chosen+n);if(document.activeElement?.classList.contains('card'))document.querySelectorAll('.card')[chosen].focus()}
 if(k==='Enter'&&e.target===document.body)start();return
 }
 if(state!=='running')return;
 if(roadMode&&['ArrowUp','ArrowDown'].includes(k)){e.preventDefault();changeEffort(k==='ArrowUp'?1:-1);return}
 if(k==='KeyE'&&!e.repeat){e.preventDefault();useItem(player)}
 if(k==='ArrowUp'||k==='ArrowDown')n=k==='ArrowUp'?-1:1;
 if(n){e.preventDefault();if(!e.repeat)steer(n)}
 if(['Space','KeyW','KeyS'].includes(k)){e.preventDefault();hold((k==='KeyS'||k==='ArrowDown')?'ease':'boost',true)}
 if(k==='KeyP'||k==='Escape'){e.preventDefault();pause()}
});
document.addEventListener('keyup',e=>{if(['Space','KeyW'].includes(e.code))hold('boost',false);if(['KeyS'].includes(e.code))hold('ease',false)});
document.addEventListener('visibilitychange',()=>{if(document.hidden)pause()});window.addEventListener('blur',pause);
function sorted(){return [...rows].sort((a,b)=>a.done&&b.done?a.done-b.done:b.d-a.d)}
// A musette fills one pocket. Held items are never replaced by a later pickup.
const items={
 gel:{name:'Espresso gel',desc:'Free sprint',color:'#ffba48'},
 pool:{name:'Pool noodle',desc:'Block one hit',color:'#6affd1'},
 donut:{name:'Bakery bait',desc:'Distract a rival',color:'#ff92c5'},
 socks:{name:'Aero socks',desc:'Cut drag',color:'#c8a1ff'},
 tow:{name:'Sticky bottle',desc:'Get a tow',color:'#69ddff'}
};
function grab(r){
 if(r.item)return;
 const trailing=rows.some(b=>b.d>r.d+10);
 const choices=trailing?['tow','tow','gel','socks','donut','pool']:['gel','pool','donut','socks'];
 const available=choices.filter(i=>i!==r.lastItem&&!(r.pool&&i==='pool'));
 r.item=available[Math.floor(Math.random()*available.length)];
 r.lastItem=r.item;r.useAt=clock+1.2+Math.random()*2.7;
 if(r===player){beep(440,.35,'triangle',1600,.11);scatter('+');say(items[r.item].name.toUpperCase()+'!  •  '+items[r.item].desc.toUpperCase(),1.55)}
}
function useItem(r){
 if(state!=='running'||clock<0||!r.item||r.done)return;
 const k=r.item,me=r===player;
 r.item=null;r.used++;
 if(me)beep(330,.35,'square',990);
 if(k==='donut'){
  const rivals=rows.filter(b=>b!==r&&!b.done).sort((a,b)=>a.d-b.d);
  const victim=rivals.find(b=>b.d>r.d)||rivals.at(-1);
  if(!victim||victim.immune>0){
   r.gel=3;if(me)say('NOBODY BIT. YOU ATE IT!');return
  }
  if(absorb(victim)){if(me)say(victim.name.toUpperCase()+' BATTED IT AWAY!');return}
  victim.bakery=2.7;victim.immune=9;victim.v*=.8;
  if(me||victim===player)say((victim===player?'YOU':victim.name.toUpperCase())+' STOPPED FOR DONUTS!');
  return
 }
 if(k==='gel'){r.gel=4;r.energy=Math.min(100,r.energy+20);r.locked=false}
 if(k==='pool')r.pool=1;
 if(k==='socks')r.socks=6;
 if(k==='tow')r.tow=4.5;
 if(me)say(({pool:'ONE NOODLE. ONE FREE HIT.',gel:'ESPRESSO! LEGS SET TO BLENDER.',socks:'SOCKS TOO TALL. UCI FURIOUS.',tow:'TEAM CAR SAYS KEEP HOLDING!'})[k])
}
function absorb(r){
 if(!r.pool)return false;
 r.pool=0;
 if(r===player){beep(150,.4,'triangle',700,.12);scatter('+');say('SHIELD SAVE! KEEP ROLLING.')}
 return true
}
// Tap either side of the road or swipe once to change lanes.
let gesture;
race.addEventListener("pointercancel",()=>{gesture=null});
race.addEventListener('pointerdown',e=>{
 if(state!=='running'||e.target.closest('button,.controls,.hudrow'))return;
 gesture={x:e.clientX,y:e.clientY,id:e.pointerId}
});
race.addEventListener('pointerup',e=>{
 if(!gesture||gesture.id!==e.pointerId||state!=='running')return;
 const dx=e.clientX-gesture.x,dy=e.clientY-gesture.y;
 gesture=null;
 if(roadMode){
  if(Math.abs(dy)>Math.max(22,Math.abs(dx)))changeEffort(-Math.sign(dy));
  else steer(Math.abs(dx)>20?Math.sign(dx):e.clientX<innerWidth/2?-1:1);
  return
 }
 if(Math.abs(dy)>20){steer(Math.sign(dy));return}
 const n=Math.abs(dx)>20?Math.sign(dx):e.clientY<innerHeight/2?-1:1;
 steer(n)
});
$('#use').onclick=()=>{useItem(player);$('#use').blur()};
const draftTime=1.6;
function findWheel(r){
 let best=null;
 for(const b of rows){
  const gap=b.d-r.d;
  if(b!==r&&!b.done&&gap>1.8&&gap<15&&Math.abs(b.x-r.x)<.32&&(!best||b.d<best.d))best=b
 }
 return best
}
function slipstream(r,dt){
 let lead=findWheel(r);
 const wasFollowing=r.draft;
 const attack=r.sprinting||r.tow>0||r.socks>0;
 if(!roadMode&&wasFollowing&&r.charge>=1&&!r.fumble&&r.lane!==r.heldLane&&r.contact<=0){
  r.sling=r===player?2.35:1.75;r.launches++;r.charge=0;
  if(r===player){say('SLINGSHOT!',1.15);beep(330,.32,'sawtooth',890,.025)}
 }
 r.draft=!!lead&&!attack&&!r.sling&&!r.fumble&&!r.bakery;
 const current=r.draft?lead.id:-1;
 if(current!==r.wheel)r.charge=0;
 r.onWheel=r.draft?(current===r.wheel?r.onWheel+dt:dt):0;
 r.wheel=current;
 if(r.draft){
  r.heldLane=r.lane;r.draftSeconds+=dt;
  let lastCharge=r.charge;r.charge=Math.min(1,r.charge+dt*clamp(1-(lead.d-r.d-4)/12,.18,1)/(r===player?1.5:draftTime));
  if(lastCharge<1&&r.charge===1&&r===player)beep(850,.2,'sine',1150,.09)
 }else r.charge=0;
 return r.draft?lead:null
}
// A smoothly capped pursuit effort on dropped CPU riders only. No position changes.
function chase(r,front){
 return r===player||r.fumble||r.bakery?0:
  clamp((front-r.d-9)/48,0,1)*clamp((finish-front-100)/180,0,1)
}

// Pick a real wheel, not the lane with the highest head count. The last rider
// of a paceline is a better target than one hidden in the middle of it.
function brain(r,dt){
 r.thinking-=dt;
 if(r.thinking>0)return;
 r.thinking=.19+Math.random()*.16;
 const hill=r.id===1&&stage(r.d)[2]>.02;
 const attacking=r.punch>0||r.sling>0||r.gel>0||r.tow>0||r.socks>0||finish-r.d<70;
 let best=-Infinity;
 for(let lane=0;lane<4;lane++){
  let score=-Math.abs(lane-r.lane)*.88+Math.random()*.35;
  let wheel=null;
  for(const b of rows){
   if(b===r||b.done||b.lane!==lane)continue;
   const gap=b.d-r.d;
   if(Math.abs(gap)<2.2)score-=5;
   if(gap>.7&&gap<31&&(!wheel||b.d<wheel.d))wheel=b
  }
  if(wheel&&!attacking&&!wheel.fumble&&!wheel.bakery){
   const gap=wheel.d-r.d;
   const speed=clamp((wheel.v-r.v)*.34,-2.8,1.2);
   score+=6.4-.12*Math.abs(gap-6)+speed;
   if(r.wheel===wheel.id)score+=1.4;
   if(r.id===2&&wheel.id===3)score+=2.2;
   if(hill&&wheel.v<r.v+.4)score-=8
  }else if(wheel&&wheel.d-r.d<8)score-=2.5;
  for(const o of events){
   const gap=o.d-r.d;
   if(gap<=0||gap>(o.type==="t"?35:23)||!o.live||o.seen.has(r.id)||Math.abs(predictedLane(o,r)-lane)>hitWidth(o)+.08)continue;
   if(o.type==='+')score+=r.energy<50?5:0;
   else if(o.type==='?')score+=!r.item&&r.id%2===Math.floor(o.z/166)%2?4.7:0;
   else score-=22
  }
  if(score>best){best=score;r.target=lane}
 }
 if(Math.random()>.11)r.lane=r.target
}
function chooseEffort(r,grade,remain){
 const hill=r.id===1&&grade>.02;
 // Karl saves a full burst. Mike attacks before the bunch reaches the river.
 if(remain<[90,72,112,84][r.id])return true;
 if(r.id===3&&remain<260)return false;
 if(r.id===2&&remain<365&&remain>316&&r.energy>50)return true;
 if(r.id===0&&r.energy>60&&rows.some(b=>b.sprinting&&b.d>r.d+3&&b.d<r.d+10))return true;
 if(r.energy>44&&gates.some(g=>g.at>r.d&&g.at-r.d<32))return true;
 if(r.punch>0)return true;
 if(r.fumble||r.bakery||r.gel||r.sling||r.energy<36)return false;
 const launch=r.charge>=1&&r.onWheel>(hill?1.65:3.4+r.id*.25);
 const crest=hill&&r.hillStart!==street(r.d);
 if(crest||launch&&r.recover<=0){
  if(crest)r.hillStart=street(r.d);
  r.punch=hill?3.7:1.3;r.recover=hill?8:13;
  return true
 }
 // Let a wheel charge before a scheduled attack.
 if(r.draft||r.recover>0)return false;
 return r.energy>65&&((r.id===2&&Math.abs(grade)<.005)||(r.id===0&&r.d>500)||(r.id===3&&r.d>860))&&(clock+r.id*3)%27<1.9
}
function scatter(type){
 for(let i=0;i<16;i++)bursts.push({a:Math.random()*6.28,v:15+Math.random()*55,t:0,c:[sun,cloud,type==='+'?'#57fac6':red][i%3]})
}
// All motion, drafting and collision timing use metres and seconds.
// Speed up live racing only. Keep the countdown and replay on wall time.
const raceRate=1.5;
const warningLead=3*raceRate;
function raceDelta(seconds){
 const countdown=Math.min(seconds,Math.max(0,-clock));
 return countdown+(seconds-countdown)*raceRate
}
const mphPerMps=3600/1609.344;
const maxSpeed=35/mphPerMps;
function acceleration(r,grade,easy,lead,front){
 const me=r===player, hurt=r.fumble||r.bakery;
 // Role-specific flat pace, climbing loss, and finite downhill gain.
 const slope=grade>0?r.climb:101;
 let target=r.pace-grade*slope;
 if(roadMode&&me&&!easy&&!r.sprinting){
  const level=r.energy<4?Math.min(3,effort):effort;
  target+=[0,-3.6,-1.6,0,1.1,2.1][level];
 }
 if(!me)target-=.3+.15*sin(clock*.5+r.id);
 if(!roadMode&&me&&front-r.d>14&&finish-front>115)target+=clamp((front-r.d-14)/26,0,1.25);
 if(me&&bike===1&&[270,603,turnaround].some(c=>r.d>=c&&r.d<c+55))target+=1.25;
 if(hurt)target*=.62;
 else{
  if(easy)target*=.72;
  if(r.sprinting)target+=r.kick;
  if(r.socks)target+=1.35;
  if(r.sling)target+=me?3.9:2.2;
  if(r.tow)target+=front-r.d>6?4.6:1.7;
  if(r.gel)target+=.75;
  if(lead&&!easy){
   const gap=lead.d-r.d;
   const wheel=lead.v+clamp((gap-3.4)*.78,-1.8,2.5);
   target=Math.min(target+(roadMode?1.25:2.4),wheel)
  }
  target+=1.55*r.chasing
 }
 if(!roadMode&&!me){
  const wait=clamp((r.d-player.d-6)/30,0,1)*clamp((finish-front-100)/120,0,1);
  target-=wait*clamp(r.v-player.v+1,0,2.4)
 }
 // Brake progressively ahead of the tight bends, then pedal out of them.
 for(const [corner,pace] of [[270,8.4],[603,8.1],[turnaround,5.1]]){
  const gap=corner-r.d;
  if(gap>=0&&gap<70)target=Math.min(target,Math.sqrt(pace*pace+3.6*gap))
 }
 target=clamp(target,2,maxSpeed);
 const strong=r.sprinting||r.sling||r.tow;
 const launch=(strong?2.35:1.6)*(me&&bike===1?1.26:1);
 const available=launch/(1+.008*r.v*r.v);
 return clamp((target-r.v)*(target<r.v?1.35:.72),-2.5,available)
}
const bikeLength=2.05, bikeWidth=.48;
function contact(r,side){
 if(r.contact>0)return;
 r.contact=.55;
 if(r===player){
  say(side?'LANE BLOCKED':'WHEEL CONTACT · MOVE OUT',.82);
  beep(125,.09,'triangle',60)
 }
}
function moveAcross(r,dt){
 r.contact=Math.max(0,r.contact-dt);
 // Critically damped steering preserves momentum when the target changes.
 // A neighbouring road lane takes about half a real second at 1.5x.
 const rate=roadMode?8:14,delta=r.x-r.lane,decay=Math.exp(-rate*dt);
 const impulse=r.lateral+rate*delta;
 const velocity=clamp((r.lateral-rate*impulse*dt)*decay,-3.2,3.2);
 const next=clamp(r.lane+(delta+impulse*dt)*decay,Math.max(0,r.x-3.2*dt),Math.min(3,r.x+3.2*dt));
 const blocked=rows.some(b=>b!==r&&!b.done&&Math.abs(r.d-b.d)<bikeLength&&
  Math.abs(next-b.x)<bikeWidth&&Math.abs(next-b.x)<Math.abs(r.x-b.x));
 if(blocked){
  r.lane=next>r.x?Math.floor(r.x):Math.ceil(r.x);r.thinking=0;
  r.lateral=0;contact(r,true)
 }else{
  r.x=next;r.lateral=velocity;
  if(Math.abs(r.lane-r.x)<.002&&Math.abs(velocity)<.02){r.x=r.lane;r.lateral=0}
 }
 r.follow+=(r.x-r.follow)*(1-Math.exp(-dt*7))
}
// Resolve the front bike first so contact propagates along a paceline.
function resolvePack(order){
 for(let i=1;i<order.length;i++){
  const r=order[i];
  for(let j=i-1;j>=0;j--){
   const b=order[j];
   if(Math.abs(r.x-b.x)>=bikeWidth||b.d-r.d>=bikeLength)continue;
   r.d=b.d-bikeLength;
   const hit=r.v-b.v>1.1;
   r.v=Math.min(r.v,b.v);
   if(hit){
    r.v*=.91;r.fumble=.24;r.sling=0;r.charge=0;r.draft=false;r.wheel=-1;
    contact(r,false)
   }else if(r.sprinting)contact(r,false);
   break
  }
 }
}
function tick(dt){
 const before=clock;clock+=dt;
 if(before<0){if(Math.floor(before)!==Math.floor(clock))beep(clock<0?350:840,.28);if(clock>=0)say('GO!',.9);return}
 for(let a of bursts)a.t+=dt;bursts=bursts.filter(a=>a.t<.68);
 let front=Math.max(...rows.map(r=>r.d));
 for(let o of events)advanceTraffic(o,front,dt);
 const previous=player.d;
 const order=rows.filter(r=>!r.done).sort((a,b)=>b.d-a.d);
 for(let r of rows){
 if(r.done)continue;
 const me=r===player, grade=stage(r.d)[2], remain=finish-r.d;
 if(!me)brain(r,dt);
 moveAcross(r,dt);
 for(const k of ['gel','tow','socks','sling','bakery','immune','punch','recover'])r[k]=Math.max(0,r[k]-dt);
 if(!me&&r.item&&clock>=r.useAt&&(r.d<finish-160||r.d<player.d-4)&&(!r.pool||r.item!=='pool'))useItem(r);
 const climbing=r.id===1&&grade>.02;
 const sprint=me?keys.boost:chooseEffort(r,grade,remain);
 let easy=me&&keys.ease&&!r.gel;
 if(!sprint||r.energy>24)r.locked=false;
 if(r.energy<.15)r.locked=true;
 r.fumble=Math.max(0,r.fumble-dt);r.sprinting=!!(r.gel||(sprint&&!easy&&!r.locked))&&!r.fumble&&!r.bakery;
 let lead=slipstream(r,dt);
 r.chasing=roadMode?0:chase(r,player.d)*clamp((finish-front-100)/120,0,1);
 let energyRate=r.gel?0:r.sprinting?-(climbing?9.5:14)/r.tank:r.draft?(easy?16:12):easy?9:1.9;
 if(roadMode&&me&&!r.sprinting&&!easy){
  energyRate=[0,8,5,1,-2.7,-6.5][effort]+(r.draft?3.8:0)-Math.max(0,grade)*34;
  if(effort>3&&r.energy<4)energyRate=0;
 }
 if(me&&bike===2&&r.draft&&energyRate>0)energyRate*=1.6;
 r.energy=clamp(r.energy+dt*energyRate,0,100);
 const accel=acceleration(r,grade,easy,lead,front);
 r.v=clamp(r.v+dt*accel,0,maxSpeed);
 r.d+=r.v*dt;
 const blend=1-Math.exp(-dt*8);
 const corner=[270,603,turnaround].reduce((v,d,i)=>v+[.15,-.16,.24][i]*Math.max(0,1-Math.abs(r.d-d)/18),0);
 const banking=roadMode?clamp((heading(r.d+5)-heading(r.d-5))*.53,-.31,.31):corner;
 r.lean+=(banking+.058*r.lateral-r.lean)*blend;
 r.throwBike=clamp(1-(remain-1)/3,0,1);
 r.attack+=(Number(!!r.sprinting)-r.attack)*blend;
 r.tuck+=(Number(!!r.draft&&!r.sprinting)-r.tuck)*blend;
 const rpm=r.fumble?0:easy?48:Math.min(94,r.v*10+Math.max(0,grade)*190)+26*r.attack;
 r.cadence+=(rpm-r.cadence)*blend;
 r.phase+=dt*r.cadence*Math.PI/30;
 for(let o of events){
 if(!o.live||o.seen.has(r.id))continue;
 const gap=o.d-r.d;
 const reach=hazardReach(o);
 if(gap>reach)continue;
 if(gap < -reach){
  o.seen.add(r.id);
  if(me&&warnings[o.type])clearHazard();
  continue
 }
 if(Math.abs(o.lane-r.x)>hitWidth(o))continue;
 o.seen.add(r.id);

 if(o.type==='?'){grab(r);continue}
 if(o.type==='+'){
 r.energy=Math.min(100,r.energy+35);r.feeds++;
 if(me){say('BOTTLE!  +35 ENERGY');beep(610,.25,'sine',1250);scatter('+')}
 }else{
 if(me)clean=0;
 if(absorb(r))continue;
 r.charge=0;r.draft=false;r.sling=0;r.wheel=-1;r.onWheel=0;
 radio.incident={at:clock,id:r.id,type:o.type};
 r.v*=me&&bike===1?.84:.72;r.fumble=me&&bike===1?.37:.52;r.hits++;r.sprinting=false;
 if(me){
 let jokes={p:['YIELD MEANS YOU, TOO!','BRAKED FOR A BACKPACK!','CROSSWALK COFFEE BREAK!'],s:['BRO, PICK A LANE!','DROPPED BY A RENTAL!','HE SAID “ON YOUR LEFT” TWICE.'],k:['KICKFLIPPED OUT OF THE DRAFT!','FOUR WHEELS. NO PEDALS.','THAT OLLIE COST YOU A SECOND!'],b:['OUTDRAFTED BY ONE HORSE!','BUGGY 1  •  CARBON 0','HAY IN THE DERAILLEUR!'],t:['HONK! THERE GOES YOUR GEL.','MIRROR CHECK!  SOUL LEFT BODY.','HE’S LATE FOR WAWA!'],c:['CRAB STOLE YOUR CLEAT!','OLD BAY TO THE FACE!','PINCHED AT THE LINE!']};
 say(jokes[o.type][Math.floor(Math.random()*3)],2.1);beep(310,.5,'sawtooth',44);scatter(o.type)
 }
 }
 }
 }
 resolvePack(order);
 for(const r of order){
 if(r.d>=finish){r.done=clock-(r.d-finish)/r.v;r.d=finish}
 }
 for(const [at,message] of [[101,'TRINITY CLIMB!'],[240,'LEFT ON OLD STATE HOUSE'],[568,'RIGHT ON MD 5 SOUTH'],[turnaround-46,'U-TURN AHEAD!'],[turnaround+8,'BACK UP MD 5!'],[1162,'DOWN TO THE RIVER!']]){
  if(previous<at&&player.d>=at&&clock>=until)say(message,1.6)
 }
 splitCheck(previous);if(!roadMode)banter();else $('#chat').hidden=true;
 if(player.d>finish-36){
  finishFrames.push({time:clock,pack:rows.map(r=>({...r}))});
  if(finishFrames.length>150)finishFrames.shift()
 }
 if(player.done)end()
}
function format(t){let n=round(t*10);return Math.floor(n/600)+':'+(n%600/10).toFixed(1).padStart(4,'0')}
function end(){
 state='results';wind();release();const order=sorted(),i=order.indexOf(player),t=player.done;
 let key=recordKey(),best;
 try{best=Number(localStorage.getItem(key));if(!best||t<best)localStorage.setItem(key,t)}catch{}
 $('#results h2').textContent=i===0?'1ST • YOU WIN!':places[i].toUpperCase()+' • FINISH!';
 $('#summary').textContent=['First back to the river. Barely.','First place in the chase group.','Podium! Please return the milk crate.','You won the group ride to breakfast.'][i];
 $('#order').innerHTML=order.map((r,j)=>'<div class="line '+(r===player?'you':'')+'">'+places[j]+'<span class="portrait p'+r.id+'"></span><span>'+r.name+(r===player?' (you)':'')+'</span><span>'+(r.done?format(r.done):round(finish-r.d)+' m back')+'</span></div>').join('');
 $('#record').textContent=bikes[bike]+' · '+(!best||t<best?'New personal best!':'Best '+format(best));
 $('#effort').textContent=roadMode?round(player.draftSeconds)+' s drafting · '+round(player.energy)+'% energy left':round(player.draftSeconds)+' s drafting · '+player.launches+' slingshots · '+player.hits+' mishaps';
 $('#primelist').textContent=gates.map((g,i)=>g.name+' · '+(primes[i]===chosen?'You':rows[primes[i]].name)).join('   /   ');
 const rival=order[i===0?1:i-1];
 const series=(roadMode?'road-duel-':'tnr-duel-')+chosen+'-'+rival.id;
 try{
  const score=JSON.parse(localStorage.getItem(series)||'[0,0]');
  score[i===0?0:1]++;
  localStorage.setItem(series,JSON.stringify(score));
  $('#duel').textContent='You '+score[0]+' – '+score[1]+' '+rival.name+' · Head to head'
 }catch{$('#duel').textContent=''}
 $('#results').showModal();
 if(typeof window.matchMedia==='function'&&!window.matchMedia('(prefers-reduced-motion: reduce)').matches)celebrate();
 [440,554,659,880].forEach((x,j)=>setTimeout(()=>{if(state==='results')beep(x,.35,'triangle',x,.1)},j*125))
}
function celebrate(){
 if(state!=='results'||!renderStage)return;
 const champ=sorted()[0],startTime=performance.now();
 state='celebrating';race.hidden=true;$('#results').close();
 const button=$('#returnRace'),title=$('#champion');
 button.hidden=title.hidden=false;button.textContent='Skip to results';
 let cracked=false;
 function stop(){
  if(state!=='celebrating')return;
  state='results';race.hidden=false;button.hidden=title.hidden=true;
  button.textContent='SLOW MOTION · Back to results';
  paint();$('#results').showModal()
 }
 button.onclick=stop;
 function draw(now){
  if(state!=='celebrating')return;
  const time=(now-startTime)/1000;
  if(time>=5.5)return stop();
  if(time>=2.76&&!cracked){
   cracked=true;beep(940,.12,'square',74,.11);beep(176,.58,'sawtooth',34,.12)
  }
  title.textContent=time<2.76?champ.name.toUpperCase()+' WINS!':time<3.42?'CRAAACK!':'WARRANTY VOID';
  renderStage(champ,time);requestAnimationFrame(draw)
 }
 requestAnimationFrame(draw)
}
$('#celebrate').onclick=celebrate;
// Replay a copy of the final two seconds. Never advance traffic, scores or the race clock.
$('#replay').onclick=()=>{
 if(!finishFrames.length||state!=='results')return;
 const saved=rows,at=clock,begin=performance.now(),first=finishFrames[0].time;
 state='replay';$('#results').close();race.hidden=true;$('#returnRace').hidden=false;
 function back(){
  state='results';rows=saved;player=rows[chosen];clock=at;race.hidden=false;
  $('#returnRace').hidden=true;paint();$('#results').showModal()
 }
 $('#returnRace').onclick=back;
 function show(now){
  if(state!=="replay")return;
  const t=first+(now-begin)/2500;
  if(t>at+1)return back();
  const sample=finishFrames.find(f=>f.time>=t)||finishFrames[finishFrames.length-1];
  clock=sample.time;
  rows=sample.pack.map(r=>({...r}));
  player=rows[chosen];
  if(t>at){
   const winner=sorted()[0];
   winner.throwBike=0;winner.salute=clamp((t-at)*3,0,1);
   winner.attack*=1-winner.salute
  }
  renderStage();requestAnimationFrame(show)
 }
 requestAnimationFrame(show)
};
function frame(now){
 if(state!=='running')return;
 let elapsed=raceDelta(clamp((now-last)*.001,0,.25));last=now;
 while(elapsed>0&&state==='running'){let dt=Math.min(1/60,elapsed);tick(dt);elapsed-=dt}
 wind();paint();if(state==='running')raf=requestAnimationFrame(frame)
}
