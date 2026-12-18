"use strict";
// Rider physiology from the club's own numbers. Power in W, mass in kg,
// drag area (CdA) in m². W′ is the work above critical power: (P2min − CP) × 120.
const roster=[
 {name:'Tim',role:'Powerhouse',mass:88.5,cp:330,p5:1250,p15:900,p60:560,p120:450,cda:.32,k:1.15,height:1.06,build:1.10,
  accent:'#81dcff',sky:'#2575d1',helmet:'#f5f6e9',tip:'Tim has the biggest engine and can sprint more than once. Only the Trinity climb really hurts him.'},
 {name:'Gabe',role:'Climber',mass:62.6,cp:295,p5:750,p15:600,p60:540,p120:420,cda:.30,k:1.6,height:1.04,build:.93,
  accent:'#60f6cc',sky:'#009c9f',helmet:'#d7e9ff',tip:'Gabe has no sprint but recovers fastest. Sit on Tim or Mike, then go clear on the Trinity climb.'},
 {name:'Mike',role:'Diesel',mass:91,cp:320,p5:1200,p15:890,p60:700,p120:460,cda:.36,k:1.1,height:1.12,build:1.05,
  accent:'#ffb75a',sky:'#eb6634',helmet:'#292a36',tip:'Mike’s big engine pays for his size in the wind, and Karl’s draft barely helps him. Sit in, then attack once the others are tired.'},
 {name:'Karl',role:'Sprinter',mass:66,cp:275,p5:1250,p15:1000,p60:600,p120:380,cda:.30,tuckCda:.24,k:.8,height:1,build:1,
  accent:'#d5acff',sky:'#8654df',helmet:'#fffef8',tip:'Karl is explosive, especially uphill, but recovers slowest. His tuck is fast on the front but costly. Hide in the draft and time one late jump.'}
];
for(const r of roster)r.wPrime=(r.p120-r.cp)*120;
// Drag saved by the rider behind, [follower][leader], in roster order Tim, Gabe, Mike, Karl.
const shelterTable=[[0,.25,.40,.15],[.42,0,.45,.18],[.35,.22,0,.12],[.38,.30,.42,0]];
let raf,chosen=0,state='menu',audioCtx,muted=false,rows=[],player,clock=0,banner='',until=0,last=0,bursts=[];
const race=$('#race'), menu=$('main'), notice=$('#notice'),header=$('header'), places=['1st','2nd','3rd','4th'];
let primes=[],autopilot=false;
const gates=[{at:250,name:'Trinity KOM'},{at:780,name:'MD 5 sprint'}];
let effort=3;
// Effort levels ask for a share of the rider's critical power.
const effortShare=[0,.55,.72,.88,1,1.15];
// How sharply each rider's sprint comes up to peak power, in race seconds.
const kickRise=[.3,.2,.2,.13];
const zones=[[.55,'Z1','RECOVERY','#8fa3c0'],[.75,'Z2','ENDURANCE','#5bd3ff'],[.9,'Z3','TEMPO','#5bf8bf'],[1.05,'Z4','THRESHOLD','#ffe14a'],[1.2,'Z5','VO2 MAX','#ffa63a'],[1.5,'Z6','ANAEROBIC','#ff6a3d'],[Infinity,'Z7','SPRINT','#ff3d6e']];
function zone(share){return zones.find(z=>share<z[0])}
function changeEffort(delta){
 effort=clamp(effort+delta,1,5);
 $('#effortLevel').textContent=effort+'/5';
 $('#effortName').textContent=zone(effortShare[effort]-.001)[2];
}
$('#harder').onclick=()=>changeEffort(1);
$('#softer').onclick=()=>changeEffort(-1);
function recordKey(){return 'tnr-power-'+chosen}
function bestLabel(){
 let best=0;
 try{best=Number(localStorage.getItem(recordKey()))}catch{}
 $('#pb').textContent=best?'Best '+format(best):'';
}
// Win a line for a quarter of W′ back.
function splitCheck(previous){
 gates.forEach(({at,name},i)=>{
  if(previous<at-55&&player.d>=at-55)say(name.toUpperCase()+' • 55 M',1.65);
  if(primes[i]===undefined){
   const crossed=rows.filter(r=>r.d>=at);
   if(crossed.length){
    const winner=crossed.sort((a,b)=>(b.d-at)/b.v-(a.d-at)/a.v)[0];
    primes[i]=winner.id;
    if(!winner.cracked)winner.wbal=Math.min(winner.wPrime,winner.wbal+.25*winner.wPrime);
    $('#split'+i).className=winner===player?'won':'';
    effects.push({type:'prime',id:winner.id});if(winner===player)shake=Math.max(shake,.35);
    if(winner===player){beep(590,.45,'triangle',1450,.11);say(name.toUpperCase()+' WON!'+(winner.cracked?'':' +25% FRESH'),2)}
    else say(winner.name.toUpperCase()+' TAKES THE '+name.toUpperCase(),1.8)
   }
  }
 })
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
// Elevation profile behind the progress bar.
{
 let lo=Infinity,hi=-Infinity;const pts=[];
 for(let d=0;d<=finish;d+=10){const h=roadHeight(d);lo=Math.min(lo,h);hi=Math.max(hi,h);pts.push([d,h])}
 const y=h=>(96-86*(h-lo)/(hi-lo)).toFixed(1);
 $('#profileFill').setAttribute('d','M0 100'+pts.map(([d,h])=>'L'+(1000*d/finish).toFixed(1)+' '+y(h)).join('')+'L1000 100Z')
}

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
const keys={boost:false};
function release(){for(let k in keys){keys[k]=false;$('#'+k).classList.remove('pressed')}}
let finishFrames=[];
// Wind: a faint rush at riding speed, and a soft, gusty roar that fades in
// from about 26 mph, so it's there at sprint speed and gone otherwise.
let windNodes;
function wind(){
 if(!audioCtx)return;
 if(!windNodes){
  const rate=audioCtx.sampleRate,buffer=audioCtx.createBuffer(1,rate*2,rate),samples=buffer.getChannelData(0);
  for(let i=0;i<samples.length;i++)samples[i]=2*Math.random()-1;
  const loop=audioCtx.createBufferSource();loop.buffer=buffer;loop.loop=true;
  const low=audioCtx.createBiquadFilter();low.type='lowpass';low.frequency.value=380;
  const band=audioCtx.createBiquadFilter();band.type='bandpass';band.Q.value=.6;band.frequency.value=700;
  const base=audioCtx.createGain(),rush=audioCtx.createGain();base.gain.value=rush.gain.value=0;
  loop.connect(low).connect(base).connect(audioCtx.destination);
  loop.connect(band).connect(rush).connect(audioCtx.destination);
  loop.start();windNodes={base,rush,band}
 }
 const on=state==='running'&&!muted,mph=player.v*mphPerMps,now=audioCtx.currentTime;
 const sprint=clamp((mph-26)/10,0,1),gust=1+.2*Math.sin(clock*1.3)+.1*Math.sin(clock*3.7);
 windNodes.base.gain.setTargetAtTime(on?.04*Math.min(1,(mph/25)**2):0,now,.25);
 windNodes.rush.gain.setTargetAtTime(on?.08*sprint*sprint*gust:0,now,.3);
 windNodes.band.frequency.setTargetAtTime(550+mph*24,now,.3)
}
function start(){
 finishFrames=[];effort=3;changeEffort(0);
 document.querySelectorAll('dialog[open]').forEach(d=>d.close());document.activeElement?.blur();menu.hidden=header.hidden=true;race.hidden=false;release();
 state='running';clock=-3;until=0;banner='';bursts=[];let lane=0;
 rows=roster.map((r,i)=>{
  const l=i===chosen?1:[0,2,3][lane++];
  return {...r,id:i,lane:l,x:l,to:l,origin:l,from:l,glide:1,lateral:0,follow:l,d:0,v:0,pwr:0,avg:0,peak:0,
   wbal:r.wPrime,fresh:1,energy:100,ceiling:r.p5,log:newLog(),phase:i*2,attack:0,stand:0,tuck:0,tucked:false,
   cadence:0,contact:0,lean:0,throwBike:0,salute:0,done:0,thinking:0,draft:false,shelter:0,wheel:-1,onWheel:0,
   sling:0,slingShelter:0,launches:0,sprinting:false,plan:'ride',planUntil:0,planPower:0,attacks:0,finalGo:false,
   draftSeconds:0,climbNote:'',seek:-1,pull:0,easeUntil:-9,planTo:0,waiting:false,waitUntil:0,breakaway:false,
   burn:0,cracked:false,cracks:0,dodge:null,crackUntil:0,cover:-1,cough:0,wobble:0,
   nerve:(Math.random()-.5)*70,mood:(Math.random()-.5)*.05}
 });
 player=rows[chosen];
 primes=[];planHazards();chase=null;
 for(let i=0;i<2;i++)$('#split'+i).className='';
 beep(350);last=performance.now();paint();raf=requestAnimationFrame(frame)
}
function home(){state='menu';document.querySelectorAll('dialog[open]').forEach(d=>d.close());race.hidden=true;menu.hidden=header.hidden=false;release();bestLabel();window.scrollTo(0,0)}
function pause(){if(state!=='running')return;state='paused';wind();cancelAnimationFrame(raf);release();$('#break').showModal()}
function resume(){if(state!=='paused')return;$('#break').close();state='running';last=performance.now();raf=requestAnimationFrame(frame)}
$('#help').onclick=()=>$('#guide').showModal();$('#ready').onclick=()=>$('#guide').close();$('#pause').onclick=pause;$('#resume').onclick=resume;$('#start').onclick=start;
document.querySelectorAll('.home').forEach(b=>b.onclick=home);document.querySelectorAll('.retry').forEach(b=>b.onclick=start);
$('#break').oncancel=e=>{e.preventDefault();resume()};$('#results').oncancel=e=>{e.preventDefault();home()};
function steer(n){if(state!=='running')return;player.lane=clamp(player.lane+n,0,3);beep(230,.06,'triangle',310)}
function steer(n){if(state!=='running')return;player.lane=clamp(player.lane+n,0,3);beep(230,.06,'triangle',310)}
function hold(k,v){keys[k]=v;$('#'+k).classList.toggle('pressed',v)}
for(let k of ['prev','next','boost']){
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
 if(['ArrowUp','ArrowDown','KeyS'].includes(k)){e.preventDefault();changeEffort(k==='ArrowUp'?1:-1);return}
 if(n){e.preventDefault();if(!e.repeat)steer(n)}
 if(['Space','KeyW'].includes(k)){e.preventDefault();hold('boost',true)}
 if(k==='KeyP'||k==='Escape'){e.preventDefault();pause()}
});
document.addEventListener('keyup',e=>{if(['Space','KeyW'].includes(e.code))hold('boost',false)});
document.addEventListener('visibilitychange',()=>{if(document.hidden)pause()});window.addEventListener('blur',pause);
function sorted(){return [...rows].sort((a,b)=>a.done&&b.done?a.done-b.done:b.d-a.d)}
// Swipe left or right to change lanes, up or down to change effort, or tap either side.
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
 if(Math.abs(dy)>Math.max(22,Math.abs(dx)))changeEffort(-Math.sign(dy));
 else steer(Math.abs(dx)>20?Math.sign(dx):e.clientX<innerWidth/2?-1:1)
});
// Riding physics. Every rider pays air drag, rolling resistance and gravity.
const rho=1.2,gravity=9.81,crr=.004,bikeMass=7.5;
const mphPerMps=3600/1609.344;
// No speed cap in the racing itself. This only stops a runaway descent.
const maxSpeed=45/mphPerMps;
function dragArea(r){return ((r.tucked?r.tuckCda:r.cda)+.025*r.stand)*(1-r.shelter)}
function resist(r,v,grade){
 const m=r.mass+bikeMass,a=Math.atan(grade);
 return .5*rho*dragArea(r)*v*v+crr*m*gravity*cos(a)+m*gravity*sin(a)
}
// Steady speed for a power, found by bisection.
function steadySpeed(r,P,grade=0){
 let lo=0,hi=30;
 for(let i=0;i<50;i++){const v=(lo+hi)/2;if(resist(r,v,grade)*v<P)lo=v;else hi=v}
 return lo
}
// W′ balance (Skiba). Recovery runs three times faster than real life so it
// matters inside a two-minute race. Karl's tuck on the front costs 70 J/s more.
function updateFreshness(r,P,dt){
 const s=3;
 if(P>r.cp)r.wbal-=(P-r.cp)*dt;
 else r.wbal+=r.k*s*(r.cp-P)*(r.wPrime-r.wbal)/r.wPrime*dt;
 if(r.tucked&&!r.draft)r.wbal-=70*dt;
 r.wbal=Math.max(0,Math.min(r.wPrime,r.wbal));
 r.fresh=r.wbal/r.wPrime;
 // Nearly empty, you can't even hold threshold. A sprint fades after about
 // eight seconds; coal smoke chokes you for a moment.
 const burn=r.burn||0,low=Math.min(1,.7+1.5*r.fresh),fade=burn<9?1:Math.max(.5,1-.07*(burn-9));
 // Every crack costs 12% of your top end for the rest of the race.
 r.ceiling=(r.cp*low+(r.p5-r.cp)*Math.pow(r.fresh,.6))*fade*(r.cough>0?.8:1)*.88**(r.cracks||0);
 if(r.cracked)r.ceiling=Math.min(r.ceiling,.68*r.cp)
}
// Rolling 15 s, 1 min and 2 min averages in 0.1 s buckets.
const windows=[[150,'p15'],[600,'p60'],[1200,'p120']];
function newLog(){return {b:new Float32Array(1200),i:0,e:0,t:0,s:[0,0,0]}}
function logPower(r,P,dt){
 const L=r.log,N=L.b.length;
 L.e+=P*dt;L.t+=dt;
 while(L.t>=.1){
  const e=L.e*.1/L.t;L.e-=e;L.t-=.1;
  windows.forEach(([n],j)=>{L.s[j]+=e-L.b[(L.i-n+N)%N]});
  L.b[L.i]=e;L.i=(L.i+1)%N
 }
}
// Hold every rolling average under the rider's best for that duration.
function capPower(r,P){
 const L=r.log,N=L.b.length;
 let cap=r.ceiling;
 windows.forEach(([n,key],j)=>{
  const room=r[key]*n*.1-L.s[j]-L.e,leaving=L.b[(L.i-n+N)%N]*10;
  cap=Math.min(cap,leaving+Math.max(0,room)/.5)
 });
 return clamp(P,0,cap)
}
function cornerSpeed(d){
 let cap=maxSpeed;
 for(const [corner,pace] of [[270,8.4],[603,8.1],[turnaround,5.1]]){
  const gap=corner-d;
  if(gap>=0&&gap<70)cap=Math.min(cap,Math.sqrt(pace*pace+3.6*gap))
 }
 return cap
}
// Sustained climbs for the banner, from the surveyed grades.
const climbs=[];
course.forEach(([s,,g],i)=>{
 const end=course[i+1]?.[0]??finish,top=climbs.at(-1);
 if(g<.02)return;
 if(top&&top.end===s)top.end=end;else climbs.push({start:s,end})
});
for(const c of climbs)c.grade=(elevation(c.end)-elevation(c.start))/(c.end-c.start);

const bikeLength=2.05, bikeWidth=.48;
function findWheel(r){
 let best=null;
 for(const b of rows){
  const gap=b.d-r.d;
  if(b!==r&&!b.done&&gap>1.8&&gap<10&&Math.abs(b.x-r.x)<.32&&(!best||b.d<best.d))best=b
 }
 return best
}
// Shelter fades from full at three metres to none at nine.
const slingTime=2;
function slipstream(r,dt){
 const lead=findWheel(r),prev=r.wheel>=0?rows[r.wheel]:null;
 // Pulling out of a wheel you have sat on carries its shelter for two seconds.
 // The longer you sat in and the faster you come past, the bigger the kick.
 if(prev&&!lead&&r.onWheel>1&&Math.abs(r.x-prev.x)>=.32&&prev.d>r.d-1){
  const strength=clamp(r.onWheel/6,0,1)*clamp((r.v-prev.v+.6)/2.4,.25,1);
  r.sling=slingTime;r.slingShelter=shelterTable[r.id][prev.id]*strength;r.launches++;
  if(r===player&&strength>.2){say('SLINGSHOT!',1.1);beep(330,.32,'sawtooth',890,.025)}
 }
 r.draft=!!lead;
 const id=lead?lead.id:-1;
 r.onWheel=lead?(id===r.wheel?r.onWheel+dt:dt):0;
 r.wheel=id;
 if(lead)r.draftSeconds+=dt;
 const near=lead?clamp((9-(lead.d-r.d))/6,0,1):0;
 r.shelter=Math.max(lead?shelterTable[r.id][lead.id]*near:0,r.sling>0?r.slingShelter*r.sling/slingTime:0);
 return lead
}
// The front of a rider's group, and how far clear the next rider up the road is.
function groupFront(r){
 let front=r.d;
 for(const b of rows.filter(b=>!b.done&&b.d>r.d).sort((a,b)=>a.d-b.d)){
  if(b.d-front>12)return [front,b.d-front];
  front=b.d
 }
 return [front,0]
}
// CPU riders. Each saves its matches for its own moment.
const finalAt=[230,140,330,160],quitAt=[.3,.25,.2,.05],cruise=[.9,.86,.9,.84],pullFor=[14,9,12,4],chaseAt=[1.08,1.05,1.12,1.05];
function think(r,grade,remain){
 const climb=grade>.03;
 if(r.plan==='attack'&&(clock>r.planUntil||r.fresh<quitAt[r.id]||r.planTo&&r.d>r.planTo)){
  r.plan='ride';
  r.breakaway=!r.planTo&&rows.every(b=>b===r||b.d<r.d-12);
  // After contesting a line, sit up and wait for the bunch.
  if(r.planTo){r.waiting=true;r.waitUntil=clock+45}r.planTo=0
 }
 if(r.cracked){r.plan='ride';return}
 if(r.plan==='cover'){
  const b=rows[r.cover],settled=r.draft&&r.wheel===b.id&&!b.sprinting&&r.onWheel>2;
  // Give up a bridge that is cooking the legs: the group will chase instead.
  if(clock>r.planUntil||r.fresh<.25||r.burn>9||b.done||b.cracked||settled){r.plan='ride';r.cover=-1}
 }
 const jump=(r.id===3&&climb?120:finalAt[r.id])+r.nerve;
 if(!r.finalGo&&remain<jump&&r.fresh>.12){r.finalGo=true;r.plan='final';return}
 // Cover a move. One fresh rider jumps on the wheel straight away; in the
 // finale everyone who can follows.
 if(r.plan==='ride'){
  const mover=rows.find(b=>b!==r&&!b.done&&(b.sprinting||b.plan==='final'||b.plan==='attack'||b.pwr>1.5*b.cp)&&b.plan!=='cover'&&!b.cracked&&b.d-r.d>-1&&b.d-r.d<30&&b.v>r.v+.8);
  const covered=mover&&rows.some(c=>c!==r&&c.plan==='cover'&&c.cover===mover.id);
  if(mover&&(r.fresh>.4&&!covered||remain<600&&r.fresh>.25)){r.plan='cover';r.cover=mover.id;r.planUntil=clock+14;r.thinking=0;return}
 }
 if(r.plan!=='ride'||remain<jump+40)return;
 const ahead=rows.filter(b=>b!==r&&!b.done&&b.d>r.d-1&&b.d-r.d<35);
 const tired=ahead.length>0&&ahead.every(b=>b.fresh<.5);
 let len=0,level=0;
 if(r.fresh>.7&&tired){len=[12,8,30,8][r.id];level=[r.p60,r.p120,r.p120*1.05,r.p120][r.id]}
 // Mike goes long once the others have spent their matches.
 else if(r.id===2&&remain<720&&remain>420&&r.attacks<1&&r.fresh>.7&&r.fresh>rows.filter(b=>b!==r).reduce((a,b)=>a+b.fresh,0)/3+.04){len=32;level=r.p120*1.05}
 else if(r.id===1&&climb&&r.fresh>.6&&primes[0]===undefined&&gates[0].at>r.d){len=30;level=r.p120*1.05;r.planTo=gates[0].at+6}
 else if(r.id===3&&climb&&r.fresh>.9&&r.mood>0&&primes[0]===undefined&&gates[0].at>r.d&&gates[0].at-r.d<90){len=9;level=r.p15;r.planTo=gates[0].at+6}
 else if(r.id===0&&r.fresh>.75&&primes[1]===undefined&&gates[1].at>r.d&&gates[1].at-r.d<70){len=10;level=r.p15;r.planTo=gates[1].at+6}
 if(len){r.plan='attack';r.planUntil=clock+len;r.planPower=level;r.attacks++}
}
// Tim, the powerhouse, can open his sprint earliest.
// Team chase. When a rider is clear, the CPU riders behind regroup and take
// turns on the front. A CPU rider up the road with you won't pull for you.
let chase=null;
function planChase(){
 const live=rows.filter(b=>!b.done).sort((a,b)=>b.d-a.d);
 if(live.length<2){chase=null;return}
 const front=[live[0]];
 for(let i=1;i<live.length&&live[i-1].d-live[i].d<=8;i++)front.push(live[i]);
 const members=live.filter(b=>!front.includes(b)&&b!==player&&!b.cracked&&b.fresh>.2&&b.plan!=='final'&&live[0].d-b.d<400);
 chase=members.length&&front.length<live.length&&finish-live[0].d>40?{front,members,gap:front.at(-1).d-members[0].d}:null
}
function chaser(r){return chase&&chase.members.includes(r)}
function sitter(r){return chase&&!autopilot&&chase.front.includes(player)&&chase.front.includes(r)&&r!==player}
function sprintFrom(r){return Math.max(90,r.v*(r.id===0?12.5:10.5))}
function cpuDemand(r,lead){
 // Wind up on 1-minute power, then sprint the last ten seconds or so.
 if(r.plan==='final')return finish-r.d>sprintFrom(r)?Math.max(r.p60*(r.id===2?1.1:r.id===0?1.15:1),r.cp):r.ceiling;
 if(r.plan==='attack')return r.planPower;
 if(r.plan==='cover'){const b=rows[r.cover];return b.d-r.d>3||b.sprinting?r.ceiling:Math.max(r.cp,b.pwr)}
 if(r.waiting){
  if(rows.some(b=>b!==r&&!b.waiting&&r.d-b.d<15)||finish-r.d<420)r.waiting=false;
  else return .62*r.cp
 }
 if(chaser(r)){
  if(clock<r.easeUntil)return .85*r.cp;
  const mate=chase.members.filter(b=>b!==r&&b.d>r.d&&b.d-r.d<40).sort((a,b)=>a.d-b.d)[0];
  // Bridge up to a teammate, or wait a moment on the front for one closing in.
  if(!lead&&mate&&mate.d-r.d>3)return r.fresh>.35?Math.max(r.p120,1.1*r.cp):1.05*r.cp;
  if(!lead){
   // Late in the race a gap that isn't closing gets everything that's left.
   const urgent=chase.gap>12&&finish-r.d<650;
   const coming=chase.members.some(b=>b!==r&&r.d-b.d>4&&r.d-b.d<30&&!b.draft&&b.fresh>.4&&b.v>r.v+.3);
   if(coming&&!urgent&&chase.gap<60)return 1.0*r.cp;
   return r.fresh>.45||urgent&&r.fresh>.2?Math.max(1.2*r.cp,.9*r.p60):r.fresh>.25?1.08*r.cp:.95*r.cp
  }
 }
 // Up the road with you: sit on, never tow you to the line.
 if(sitter(r)&&!lead&&player.d<r.d&&r.d-player.d<6&&clock>r.easeUntil+3){r.easeUntil=clock+2.5;r.thinking=0}
 if(clock<r.easeUntil)return .7*r.cp;
 const ahead=rows.filter(b=>b!==r&&!b.done&&b.d>r.d),behind=rows.filter(b=>b!==r&&!b.done&&b.d<=r.d);
 if(!lead){
  const [front,gap]=groupFront(r);
  // At the front of a group, chase anyone clear up the road. A clear leader rides a time trial.
  if(front-r.d<3&&gap>12&&gap<800&&r.fresh>.35){
   // A real gap gets a real chase: up to 2-minute power while there's something left.
   const base=chaseAt[r.id]*(gap>25?1.12:1.04)*r.cp;
   return gap>25&&r.fresh>.5?Math.max(base,r.p120):base
  }
  if(r.breakaway){
   if(!behind.length||r.d-Math.max(...behind.map(b=>b.d))<8||finish-r.d<finalAt[r.id])r.breakaway=false;
   else return (r.fresh>.5?.97:.88)*r.cp
  }
 }
 // Drop back to get behind the chosen wheel, or bridge up to it.
 const seek=r.seek>=0?rows[r.seek]:null;
 if(seek&&!lead){
  const gap=seek.d-r.d;
  if(gap<2.6&&Math.abs(seek.x-r.x)>.32)return .6*r.cp;
  if(seek.sprinting&&finish-r.d<500&&r.fresh>.3)return r.ceiling;
  // Losing a wheel is expensive to fix: get back on hard while it's still close.
  if(gap>4&&r.fresh>.3)return gap>12?chaseAt[r.id]*r.cp:Math.max(1.1*r.cp,r.p120*.95)
 }
 return (!lead&&r.fresh<.5?.8:cruise[r.id]+r.mood)*r.cp
}
// Change lanes only into free space. Never cut between the player and the wheel they hold.
function laneFree(r,lane){
 return rows.every(b=>{
  if(b===r||b.done||Math.abs(b.x-lane)>.6)return true;
  const gap=b.d-r.d;
  if(gap>-3.5&&gap<2.6)return false;
  if(b===player&&player.draft&&gap<0){const w=rows[player.wheel];if(w&&w.d>r.d)return false}
  return true
 })
}
// Look for the wheel that shelters you most, drop in behind it, and come
// around a wheel that rides slower than you want to go.
function steerCpu(r){
 r.seek=-1;
 if(r.glide<1)return;
 // Dodge what's in the road (most of the time), and get out of the truck's way.
 const danger=hazardAhead(r);
 if(danger&&Math.abs(danger.x-r.x)<.8&&r.dodge!==danger.h){
  r.dodge=danger.h;
  if(Math.random()<.8){
   const away=[r.lane-1,r.lane+1].filter(l=>l>=0&&l<4&&laneFree(r,l)).sort((a,b)=>Math.abs(b-danger.x)-Math.abs(a-danger.x))[0];
   if(away!==undefined){r.lane=away;return}
  }
 }
 const truck=hazards.find(h=>h.type==='truck'&&(h.state==='coming'||h.state==='cutting')&&r.d-h.d<45&&h.d-r.d<6);
 if(truck&&r.lane===0&&laneFree(r,1)){r.lane=1;return}
 // In a chase, line up behind the next teammate up the road.
 if(chaser(r)&&clock>=r.easeUntil&&r.plan==='ride'){
  const mate=chase.members.filter(b=>b!==r&&b.d>r.d+.5&&b.d-r.d<30).sort((a,b)=>a.d-b.d)[0];
  if(mate){
   r.seek=mate.id;
   const lane=Math.round(mate.x),step=r.lane+Math.sign(lane-r.lane);
   if(lane!==r.lane&&mate.d-r.d>2.6&&laneFree(r,step))r.lane=step;
   return
  }
 }
 if(clock<r.easeUntil){
  const sat=rows.some(b=>b.draft&&b.wheel===r.id);
  if(sat)for(const lane of [r.lane+1,r.lane-1])if(lane>=0&&lane<4&&laneFree(r,lane)){r.lane=lane;break}
  return
 }
 const grade=stage(r.d)[2];
 const pace=steadySpeed(r,cruise[r.id]*r.cp,grade);
 if(r.plan==='cover'){
  const b=rows[r.cover],lane=Math.round(b.x),step=r.lane+Math.sign(lane-r.lane);
  r.seek=b.id;
  if(lane!==r.lane&&b.d-r.d>2.6&&laneFree(r,step))r.lane=step;
  return
 }
 if(r.plan!=='ride'){
  const clear=lane=>!rows.some(b=>b!==r&&!b.done&&Math.abs(b.x-lane)<.6&&b.d-r.d>-1&&b.d-r.d<12);
  if(!clear(r.lane))for(const lane of [r.lane-1,r.lane+1])if(lane>=0&&lane<4&&laneFree(r,lane)&&clear(lane)){r.lane=lane;break}
  return
 }
 const [front,away]=groupFront(r),bridge=away>12&&away<800&&r.fresh>.6&&finish-r.d>finalAt[r.id]+60;
 const freshest=rows.filter(b=>b!==player&&!b.done&&Math.abs(b.d-r.d)<15).every(b=>b.fresh<=r.fresh);
 let best=null,score=-Infinity;
 for(const b of rows){
  const gap=b.d-r.d;
  if(b===r||b.done||gap<.5||gap>30)continue;
  if((clock<b.easeUntil||b.waiting)&&gap<14)continue;
  // With a rider clear up the road, the freshest rider comes through to chase.
  if(bridge&&b.d>=front-1&&b.pwr<b.cp&&freshest)continue;
  // Come through when the wheel is clearly soft-pedalling.
  if(gap<14&&r.fresh>.55&&finish-r.d>500&&b.v<.88*pace)continue;
  let s=8*shelterTable[r.id][b.id]-.12*Math.abs(gap-3)-.5*Math.abs(b.x-r.x)+(r.wheel===b.id?1.5:0);
  // In the finale, ride the wheel most likely to go.
  if(finish-r.d<500)s+=(b.sprinting?4:0)+3*b.fresh*b.p5/1250
  if(s>score){score=s;best=b}
 }
 if(best){
  r.seek=best.id;
  const lane=Math.round(best.x),step=r.lane+Math.sign(lane-r.lane);
  if(lane!==r.lane&&best.d-r.d>2.6&&laneFree(r,step))r.lane=step;
  return
 }
 // No wheel worth having: keep the lane ahead clear.
 const blocked=rows.some(b=>b!==r&&!b.done&&Math.abs(b.x-r.lane)<.6&&b.d-r.d>.5&&b.d-r.d<10);
 if(blocked)for(const lane of [r.lane-1,r.lane+1])if(lane>=0&&lane<4&&laneFree(r,lane)){r.lane=lane;break}
}
function contact(r,side){
 if(r.contact>0)return;
 r.contact=.55;
 if(!side){effects.push({type:'contact',id:r.id});if(r===player){shake=Math.max(shake,.7);hitStop=.07}}
 if(r===player){say(side?'LANE BLOCKED':'WHEEL CONTACT',.82);beep(125,.09,'triangle',60)}
}
// Lane changes glide over 0.4 s of real time and lean into the move.
function moveAcross(r,dt){
 r.contact=Math.max(0,r.contact-dt);
 if(r.lane!==r.to){r.origin=r.glide<1?r.origin:r.to;r.from=r.x;r.to=r.lane;r.glide=0}
 const before=r.x;
 if(r.glide<1){
  r.glide=Math.min(1,r.glide+dt/(.4*raceRate));
  const t=r.glide,next=r.from+(r.to-r.from)*t*t*(3-2*t);
  const blocked=rows.some(b=>b!==r&&!b.done&&Math.abs(r.d-b.d)<bikeLength&&
   Math.abs(next-b.x)<bikeWidth&&Math.abs(next-b.x)<Math.abs(r.x-b.x));
  if(blocked){r.lane=r.to=r.origin;r.from=r.x;r.glide=0;r.thinking=0;contact(r,true)}
  else r.x=next
 }
 r.lateral=(r.x-before)/dt;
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
   if(hit){r.v*=.94;r.sling=0;contact(r,false)}
   break
  }
 }
}
// All motion uses metres and seconds. Live racing runs 1.5x faster than
// the wall clock; the countdown and replay stay on wall time.
const raceRate=1.5;
function raceDelta(seconds){
 const countdown=Math.min(seconds,Math.max(0,-clock));
 return countdown+(seconds-countdown)*raceRate
}
const burnLimit=16;
function ride(r,dt){
 const me=r===player&&!autopilot,grade=stage(r.d)[2],remain=finish-r.d;
 if(!me){r.thinking-=dt;if(r.thinking<=0){r.thinking=.22+Math.random()*.12;think(r,grade,remain);steerCpu(r)}}
 moveAcross(r,dt);
 r.sling=Math.max(0,r.sling-dt);
 const lead=slipstream(r,dt);
 // Sprinting into the back of a wheel only holds it. Pull out to use the power.
 const boost=me&&keys.boost&&!r.cracked&&r.wobble<=0;
 r.boxed=boost&&!!lead&&lead.d-r.d<3.4;
 const attacking=me?boost&&!r.boxed:r.plan!=='ride'&&!(r.plan==='cover'&&lead);
 // Take a pull on the front, then ease off and swing over to let the line through.
 if(!me){
  const sitters=rows.some(b=>b.draft&&b.wheel===r.id);
  r.pull=!lead&&sitters&&!attacking?r.pull+dt:0;
  if(r.pull>(chaser(r)?5:pullFor[r.id]+r.mood*40)||sitters&&!lead&&!attacking&&r.fresh<.45&&clock>r.easeUntil+6){r.pull=0;r.easeUntil=clock+3.5;r.thinking=0}
 }
 // CPU riders feel their legs going and sit down before they crack.
 const spent=!me&&r.burn>burnLimit-2.5;
 r.sprinting=!r.cracked&&!spent&&(me?boost:r.plan==='final'&&remain<sprintFrom(r)||r.plan==='attack'&&r.planPower>=r.p60||r.plan==='cover'&&!lead);
 r.tucked=!!r.tuckCda&&!r.sprinting&&!r.cracked&&(me?effort>=2:r.draft);
 let want=me?(boost?r.ceiling:effortShare[effort]*r.cp):cpuDemand(r,lead);
 if(spent)want=Math.min(want,Math.max(r.cp,.95*r.p60));
 // Everyone rolls off the line together.
 if(clock<5&&!r.sprinting)want=Math.max(want,(r.p60+r.cp)/2);
 // On a wheel you soft-pedal to hold the gap, unless you're attacking.
 if(lead&&!attacking){
  // CPU riders fight to hold a wheel, uphill too, while they have something left.
  // Late in the race, follow a wheel that jumps.
  // Everyone surges up to their 2-minute power to stay on a wheel while fresh.
  const surge=r.fresh>.5?Math.max(1.15*r.cp,r.p120):(r.fresh>.25?1.15:1)*r.cp;
  if(!me)want=Math.max(want,lead.sprinting&&(remain<500||r.plan==='cover')&&r.fresh>.3?r.ceiling:surge);
  else want=Math.max(want+.25*r.cp,surge);
  const vt=lead.v+clamp((lead.d-r.d-2.7)*.7,-1.5,1.5);
  want=Math.min(want,Math.max(0,(resist(r,vt,grade)+(r.mass+bikeMass)*(vt-r.v)/.8)*Math.max(vt,1)))
 }
 const bend=cornerSpeed(r.d);
 if(r.v>bend)want=0;
 // Cracked: back to Z2 until you've recovered, and you can't answer anything.
 if(r.cracked)want=Math.min(want,.68*r.cp);
 // A hit leaves you freewheeling for a moment.
 if(r.wobble>0){r.wobble-=dt;want=0}
 // Reach near-peak sprint power in about 0.3 s of real time. Easing off
 // fades over a couple of seconds instead of stopping dead.
 const easing=want<r.pwr&&!lead&&r.v<=bend&&r.wobble<=0;
 r.pwr+=(want-r.pwr)*(1-Math.exp(-dt/(want>r.pwr&&r.sprinting?kickRise[r.id]:easing?1.5:.45)));
 r.pwr=capPower(r,r.pwr);
 // Sprint burn builds about 1.2 a second at 15-second power and faster near
 // peak power, so an all-out sprint lasts 12 to 14 s before you crack. It
 // drains slowly, so a second effort soon after costs more.
 r.burn=r.sprinting||r.pwr>1.1*r.p60?r.burn+dt*(.5+.7*(r.pwr/r.p15)**2):Math.max(0,r.burn-dt*.35);
 r.cough=Math.max(0,r.cough-dt);
 logPower(r,r.pwr,dt);
 updateFreshness(r,r.pwr,dt);
 if(!r.cracked&&(r.wbal<=.02*r.wPrime||r.burn>burnLimit)){
  // Going too deep empties the tank, not just the legs.
  if(r.burn>burnLimit){r.wbal=Math.min(r.wbal,.1*r.wPrime);r.fresh=r.wbal/r.wPrime;r.burn=6}
  r.cracked=true;r.cracks++;r.crackUntil=clock+10;r.plan='ride';r.cover=-1;
  if(me){say('CRACKED! · BACK TO Z2 TO RECOVER',2.6);beep(180,.5,'sawtooth',70,.03)}
  else if(Math.abs(r.d-player.d)<40)say(r.name.toUpperCase()+' HAS CRACKED!',1.8)
 }
 if(r.cracked&&clock>r.crackUntil&&r.fresh>.4){r.cracked=false;if(me)say('RECOVERED',1.2)}
 r.energy=100*r.fresh;
 r.avg+=(r.pwr-r.avg)*(1-Math.exp(-dt/2));
 r.peak=Math.max(r.peak,r.pwr);
 if(r.v>bend)r.v=Math.max(bend,r.v-3.2*dt);
 else{
  const force=Math.min(650,r.pwr/Math.max(r.v,1.5));
  let accel=(force-resist(r,r.v,grade))/((r.mass+bikeMass)*1.04);
  // A bike carries its speed: on the flat, slowing down is gentler than the bare sums.
  if(accel<0&&grade<.02)accel*=.7;
  r.v=clamp(r.v+dt*accel,0,maxSpeed)
 }
 r.d+=r.v*dt;
 for(const h of hazards)if(h.state!=='done'&&h.state!=='waiting'&&hazardHit(r,h)&&me)hitStop=.07;
 if(inSmoke(r)){if(me&&r.cough<=0)say('COAL ROLLED! *COUGH*',1.8);r.cough=2.2}
 const blend=1-Math.exp(-dt*8);
 const banking=clamp((heading(r.d+5)-heading(r.d-5))*.53,-.31,.31);
 r.lean+=(banking+.058*r.lateral-r.lean)*blend;
 r.throwBike=clamp(1-(remain-1)/3,0,1);
 // Stand to sprint, and on steep ramps when pushing hard.
 const stand=r.sprinting?1:grade>.045&&r.pwr>.95*r.cp?.7:0;
 r.stand+=(stand-r.stand)*blend;r.attack=r.stand;
 r.tuck+=(Number(r.tucked||r.draft&&!r.sprinting)-r.tuck)*blend;
 const rpm=r.v<.2?0:Math.min(102,r.v*8.2+Math.max(0,grade)*150)+18*r.attack;
 r.cadence+=(rpm-r.cadence)*blend;
 r.phase+=dt*r.cadence*Math.PI/30;
 // Call out anyone who goes clear on a climb.
 if(grade>.03&&r.climbNote!==street(r.d)&&(attacking||r.stand>.5)&&rows.every(b=>b===r||b.d<r.d-6)){
  r.climbNote=street(r.d);
  say(me?'YOU’RE CLEAR ON THE CLIMB!':r.name.toUpperCase()+' ATTACKS ON THE CLIMB!',2)
 }
}
function tick(dt){
 const before=clock;clock+=dt;
 if(before<0){if(Math.floor(before)!==Math.floor(clock))beep(clock<0?350:840,.28);if(clock>=0)say('GO!',.9);return}
 for(let a of bursts)a.t+=dt;bursts=bursts.filter(a=>a.t<.68);
 stepHazards(dt);planChase();
 const previous=player.d;
 const order=rows.filter(r=>!r.done).sort((a,b)=>b.d-a.d);
 for(const r of order)ride(r,dt);
 resolvePack(order);
 for(const r of order){
  if(r.d>=finish){r.done=clock-(r.d-finish)/r.v;r.d=finish;if(r===player){effects.push({type:'finish',id:r.id});shake=Math.max(shake,.45)}}
 }
 for(const c of climbs){
  if(previous<c.start-60&&player.d>=c.start-60)say('CLIMB '+round(c.grade*100)+'% · '+round((c.end-c.start)/10)*10+' m',2.4)
 }
 for(const [at,message] of [[240,'LEFT ON OLD STATE HOUSE'],[568,'RIGHT ON MD 5 SOUTH'],[turnaround-46,'U-TURN AHEAD!'],[turnaround+8,'BACK UP MD 5!'],[1162,'DOWN TO THE RIVER!']]){
  if(previous<at&&player.d>=at&&clock>=until)say(message,1.6)
 }
 // Point out the sprint window once you've sat on a wheel.
 if(previous<finish-250&&player.d>=finish-250&&clock>=until)say('250 m · GET ON A WHEEL',1.8);
 if(previous<finish-150&&player.d>=finish-150)say('150 m · SPRINT!',1.6);
 splitCheck(previous);
 if(player.d>finish-36){
  finishFrames.push({time:clock,pack:rows.map(r=>({...r}))});
  if(finishFrames.length>150)finishFrames.shift()
 }
 // With every rider on autopilot the race runs until all four finish.
 if(autopilot?rows.every(r=>r.done):player.done)end()
}
function format(t){let n=round(t*10);return Math.floor(n/600)+':'+(n%600/10).toFixed(1).padStart(4,'0')}
function end(){
 state='results';wind();release();const order=sorted(),i=order.indexOf(player),t=player.done;
 let key=recordKey(),best;
 try{best=Number(localStorage.getItem(key));if(!best||t<best)localStorage.setItem(key,t)}catch{}
 $('#results h2').textContent=i===0?'1ST • YOU WIN!':places[i].toUpperCase()+' • FINISH!';
 $('#summary').textContent=['First back to the river. Barely.','First place in the chase group.','Podium! Please return the milk crate.','You won the group ride to breakfast.'][i];
 $('#order').innerHTML=order.map((r,j)=>'<div class="line '+(r===player?'you':'')+'">'+places[j]+'<span class="portrait p'+r.id+'"></span><span>'+r.name+(r===player?' (you)':'')+'</span><span>'+(r.done?format(r.done):round(finish-r.d)+' m back')+'</span></div>').join('');
 $('#record').textContent=!best||t<best?'New personal best!':'Best '+format(best);
 const z=zone(player.peak/player.cp);
 $('#effort').textContent=round(player.draftSeconds)+' s drafting · '+round(100*player.fresh)+'% fresh at the line · peak '+z[1]+' '+z[2].toLowerCase();
 $('#primelist').textContent=gates.map((g,i)=>g.name+' · '+(primes[i]===chosen?'You':rows[primes[i]].name)).join('   /   ');
 const rival=order[i===0?1:i-1];
 const series='power-duel-'+chosen+'-'+rival.id;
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
// Hit-stop: a contact freezes the race for a few frames.
let hitStop=0;
function frame(now){
 if(state!=='running')return;
 const wall=clamp((now-last)*.001,0,.25);
 if(hitStop>0){hitStop-=wall;last=now;paint();raf=requestAnimationFrame(frame);return}
 let elapsed=raceDelta(wall);last=now;
 while(elapsed>0&&state==='running'){let dt=Math.min(1/60,elapsed);tick(dt);elapsed-=dt}
 wind();paint();if(state==='running')raf=requestAnimationFrame(frame)
}
