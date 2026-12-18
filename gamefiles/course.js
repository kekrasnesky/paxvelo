"use strict";
// Race GPX + TCX, local metres (distance, east, south, elevation).
// Normalize the track's distance axis to the declared lap. Drop the spur
// with a duplicate station at 548 m. © OpenStreetMap contributors, ODbL.
const trace=[
 [0,0,0,2.17],
 [7.33,-6.99,-2.22,2.17],
 [17.19,-16.61,0,2.22],
 [104.9,-66.42,72.28,3.92],
 [143.94,-90.02,103.42,5.78],
 [202.51,-132.84,143.45,8.8],
 [243.02,-165.18,167.91,10.29],
 [261.71,-178.29,181.26,10.57],
 [269.69,-180.04,189.04,10.64],
 [275.24,-180.04,194.6,10.64],
 [289.93,-170.42,205.72,10.6],
 [354.25,-122.36,248.53,10.65],
 [418.56,-74.29,291.34,10.42],
 [511.07,-7.87,355.84,10.63],
 [536.47,12.24,371.41,10.78],
 [547.06,12.24,371.41,10.78],
 [560.49,24.47,376.97,10.67],
 [568.43,32.34,375.86,10.67],
 [579.42,42.82,372.52,10.67],
 [603.46,62.05,358.06,9.83],
 [639.89,85.65,385.86,10.2],
 [718.24,145.08,437.02,12.18],
 [759.64,180.04,459.26,12.64],
 [820.64,234.66,486.5,12.8],
 [881.63,289.28,513.74,12.82],
 [942.62,234.66,486.5,12.8],
 [1003.62,180.04,459.26,12.64],
 [1045.02,145.08,437.02,12.18],
 [1123.37,85.65,385.86,10.2],
 [1159.8,62.05,358.06,9.83],
 [1234.83,23.6,293.57,7.18],
 [1280.21,4.37,252.42,5.83],
 [1303.78,-3.5,230.18,5.22],
 [1346.89,-12.24,187.93,4.25],
 [1375.01,-16.61,160.13,3.43],
 [1386.15,-17.48,149.01,3.43],
 [1436.16,-18.35,98.97,2.73],
 [1459.63,-15.73,75.62,2.54],
 [1487.75,-11.36,47.82,2.41],
 [1525.25,-3.5,11.12,2.24]
];
const finish=trace.at(-1)[0];
const turnaround=trace[24][0];
const streets=[
 [0,'River Center'],[17,'Trinity Church Rd'],[270,'Old State House Rd'],
 [603,'MD 5 South'],[turnaround-23,'Turnaround'],[turnaround+18,'MD 5 North'],
 [1160,'Point Lookout Rd'],[1375,'Riverfront']
];
const course=trace.slice(0,-1).map(([s,x,y,h],i)=>{
 const [end,east,south,height]=trace[i+1];
 return [s,streets.filter(a=>a[0]<=s+1).at(-1)[1],(height-h)/(end-s),Math.atan2(south-y,east-x)]
});
function segment(d){
 let i=0;while(i+1<course.length&&d>=course[i+1][0])i++;
 return i
}
function stage(d){return course[segment(d)]}
function elevation(d){
 const i=segment(d),[s,,,height]=trace[i];
 return height+(clamp(d,0,finish)-s)*course[i][2]
}
function street(d){return streets.filter(a=>a[0]<=d).at(-1)[1]}
// Spread each change in bearing over a bike-friendly bend. The out-and-back
// has no specified turn direction, so round the cone to the left.
const bends=course.slice(1).map(([s,,,angle],i)=>{
 const delta=angle-course[i][3];
 return [s,s===turnaround?-Math.PI:Math.atan2(sin(delta),cos(delta)),s===turnaround?39:24]
});
const bearings=Float32Array.from({length:Math.ceil(finish)+150},(_,d)=>{
 let angle=course[0][3];
 for(let [s,turn,w] of bends){
  const t=clamp((d-s+w)/(2*w),0,1);
  angle+=turn*t*t*(3-2*t)
 }
 return angle
});
function heading(d){
 const a=clamp(d,0,bearings.length-2),i=Math.floor(a);
 return bearings[i]+(bearings[i+1]-bearings[i])*(a-i)
}
// Soften the surveyed grade breaks over a short rolling window. Sample
// the resulting elevation spline for every mesh attached to the road.
const heights=Float32Array.from({length:Math.ceil(finish)+32},(_,i)=>{
 let sum=0;
 for(let j=-10;j<=10;j++)sum+=elevation(i-15+j)*(11-Math.abs(j));
 return sum/121
});
function roadHeight(d){
 const t=clamp(d+15,1,heights.length-3),i=Math.floor(t),u=t-i;
 const a=heights[i],b=heights[i+1],m=(b-heights[i-1])*.5,n=(heights[i+2]-a)*.5;
 return a+u*(m+u*(3*(b-a)-2*m-n+u*(2*(a-b)+m+n)))
}
// Integrate the tangent both behind and ahead of the rider. Previously the
// camera-side ten metres were straight even in the middle of a bend.
function roadCurve(d){
 const origin=heading(d),samples=new Float32Array(261);
 function slope(x){return .68*Math.tanh((heading(d+x)-origin)/.77)}
 for(let i=25;i<samples.length;i++)samples[i]=samples[i-1]+.5*slope((i-24.5)*.5);
 for(let i=23;i>=0;i--)samples[i]=samples[i+1]-.5*slope((i-23.5)*.5);
 return x=>{
  const t=clamp(24+x*2,0,samples.length-2),i=Math.floor(t);
  return samples[i]+(samples[i+1]-samples[i])*(t-i)
 }
}
const mapPts=trace.map(([s,x,y])=>[49+x*.205,11+y*.205]);
// Separate the two directions of Route 5 on the small map.
for(let i=20;i<24;i++){mapPts[i][0]-=2.6;mapPts[i][1]+=3.1}
for(let i=25;i<29;i++){mapPts[i][0]+=2.6;mapPts[i][1]-=3.1}
function drawRoute(d){
 const i=segment(d),t=clamp((d-trace[i][0])/(trace[i+1][0]-trace[i][0]),0,1);
 const p=mapPts[i].map((v,j)=>v+(mapPts[i+1][j]-v)*t);
 $('#mapTrail').setAttribute('points',[...mapPts.slice(0,i+1),p].join(' '));
 $('#mapRider').setAttribute('transform','translate('+p.join(' ')+')');
}
$('#mapRoad').setAttribute('points',mapPts.join(' '));
drawRoute(0);
// Road hazards, placed fresh each race: a coal-rolling pickup that passes on the
// left and cuts in, people at the crosswalks, and a squirrel or two. Positions
// are course metres (d) and lanes (x): riders use lanes 0–3 on the right-hand
// side. The double yellow is at about −0.8 and the road runs from −3.3 to 4.3.
const crossings=[72,332,507,1202,1395];
let hazards=[],smoke=[];
function planHazards(){
 hazards=[];smoke=[];
 const shuffled=crossings.slice().sort(()=>Math.random()-.5);
 const trucks=[260+Math.random()*260];
 if(Math.random()<.45)trucks.push(930+Math.random()*220);
 for(const at of trucks)hazards.push({type:'truck',at,d:0,x:-1,v:0,state:'waiting',t:0,honk:false,rolled:false});
 for(const at of shuffled.slice(0,2+(Math.random()<.5)))
  hazards.push({type:'walker',at,d:at,x:0,dir:0,state:'waiting',t:0,stall:Math.random()<.4,look:Math.random()*6,warned:false,hit:new Set()});
 for(let i=0;i<1+(Math.random()<.6);i++)
  hazards.push({type:'squirrel',at:140+Math.random()*1250,d:0,x:0,dir:1,state:'waiting',t:0,turn:0,hops:0,hit:new Set()});
}
// The truck runs 7 m/s faster than you, passes over the double yellow, swings
// in after passing, then guns it.
function stepTruck(h,dt){
 if(h.state==='waiting'){
  if(player.d<h.at)return;
  h.state='coming';h.d=player.d-75;h.v=player.v+7;h.t=0
 }
 h.t+=dt;
 const gap=h.d-player.d;
 if(h.state==='coming'&&!h.honk&&gap>-38){
  h.honk=true;say('TRUCK BACK! ◀ MOVE RIGHT',2.2);beep(136,.55,'sawtooth',86);beep(178,.5,'square',153)
 }
 if(h.state==='coming'&&gap>4){h.state='cutting';h.t=0}
 if(h.state==='cutting'){
  const t=clamp(h.t/1.6,0,1);
  h.x=-1+.42*Math.sin(Math.PI*t);
  if(t>=1){h.state='gone';h.t=0}
 }
 h.v=Math.max(h.v,(h.state==='gone'?Math.min(30,player.v+7+h.t*4):player.v+7));
 h.d+=h.v*dt;
 // Coal: a black plume from the stacks while it passes the bunch.
 const near=rows.some(r=>!r.done&&h.d-r.d>-8&&h.d-r.d<22);
 if(near&&h.state!=='waiting'&&Math.random()<dt*26){
  if(!h.rolled&&gap>-6){h.rolled=true;beep(70,.7,'sawtooth',40,.05)}
  smoke.push({d:h.d-1.4+(Math.random()-.5),x:h.x+(Math.random()-.5)*.3,h:2.7,r:.45,t:0,life:3.2+Math.random()*1.4,drift:.35+Math.random()*.35})
 }
 if(h.state==='gone'&&h.d-player.d>160)h.state='done'
}
function stepWalker(h,dt){
 if(h.state==='waiting'){
  if(player.d<h.at-58)return;
  h.state='crossing';h.dir=Math.random()<.5?1:-1;h.x=h.dir>0?-3.6:4.7;h.t=0
 }
 h.t+=dt;
 // Some stop mid-road to read their phone.
 const stopped=h.stall&&h.x>.2&&h.x<2.8&&h.t%5>2.5&&h.t<9;
 h.moving=!stopped;
 if(!stopped)h.x+=h.dir*.95*dt;
 if(!h.warned&&player.d>h.at-48){h.warned=true;say('PEDESTRIAN AHEAD!',1.6)}
 if(h.x<-3.9||h.x>5)h.state='done'
}
function stepSquirrel(h,dt){
 if(h.state==='waiting'){
  if(player.d<h.at-26)return;
  h.state='darting';h.d=h.at;h.dir=Math.random()<.5?1:-1;h.x=h.dir>0?-3.1:4.5;h.t=0;h.turn=.2
 }
 h.t+=dt;h.turn-=dt;
 // Skittish: reverse at random, sometimes bolt back where it came from.
 if(h.turn<=0){h.turn=.22+Math.random()*.45;if(Math.random()<.55)h.dir*=-1;h.hops++}
 h.x+=h.dir*2.4*dt;h.d+=(Math.random()-.4)*1.5*dt;
 if(h.t>1&&(h.x<-3.2||h.x>4.6)||h.t>7)h.state='done'
}
function stepHazards(dt){
 for(const h of hazards){
  if(h.state==='done')continue;
  if(h.type==='truck')stepTruck(h,dt);else if(h.type==='walker')stepWalker(h,dt);else stepSquirrel(h,dt)
 }
 for(const p of smoke){p.t+=dt;p.r+=dt*.75;p.h+=dt*.25;p.x+=p.drift*dt}
 smoke=smoke.filter(p=>p.t<p.life);
}
// Where a hazard will be when a rider reaches it, and how wide it is in lanes.
function hazardReach(h){return h.type==='truck'?[2.9,.86]:h.type==='walker'?[.7,.42]:[.45,.3]}
function hazardAhead(r){
 let worst=null;
 for(const h of hazards){
  if(h.state==='done'||h.state==='waiting'||h.type==='truck')continue;
  const gap=h.d-r.d;
  if(gap<-.5||gap>r.v*1.6+5)continue;
  const t=gap/Math.max(r.v,3),x=h.type==='walker'&&h.moving!==false?h.x+h.dir*.95*t:h.x;
  if(x>-.8&&x<3.8&&(!worst||gap<worst.gap))worst={h,gap,x}
 }
 return worst
}
// Contact with a hazard: what it costs and what you hear about it.
const hazardLines={
 truck:['RUN OFF THE ROAD!','THAT MIRROR WAS CLOSE!','HE DIDN’T EVEN SLOW DOWN!'],
 walker:['CROSSWALK! YOU YIELD!','SORRY! SORRY!','EYES UP, BOTH OF YOU!'],
 squirrel:['SQUIRREL!','IT WENT LEFT. THEN RIGHT. THEN LEFT.','NUTS!']
};
function hazardHit(r,h){
 const [reach,width]=hazardReach(h);
 if(Math.abs(h.d-r.d)>reach||Math.abs(h.x-r.x)>width)return false;
 if(h.type==='truck'){if(h.state!=='cutting'&&h.state!=='coming')return false}
 else{if(h.hit.has(r.id))return false;h.hit.add(r.id)}
 if(r.wobble>0)return false;
 const keep={truck:.62,walker:.55,squirrel:.8}[h.type];
 r.v*=keep;r.wobble={truck:1,walker:1.1,squirrel:.5}[h.type];r.sling=0;r.onWheel=0;
 if(h.type==='truck'&&r.x<.8){r.lane=Math.max(r.lane,1)}
 if(h.type==='squirrel')h.dir*=-1,h.turn=.3;
 effects.push({type:'contact',id:r.id});
 if(r===player){
  shake=Math.max(shake,.8);
  const lines=hazardLines[h.type];say(lines[Math.floor(Math.random()*lines.length)],2);beep(110,.35,'sawtooth',50)
 }else if(Math.abs(r.d-player.d)<30)say(r.name.toUpperCase()+(h.type==='squirrel'?' NEARLY HIT A SQUIRREL!':h.type==='walker'?' HAD TO STOP FOR A WALKER!':' GOT RUN OFF THE ROAD!'),1.6);
 return true
}
// Coal smoke: riders inside a plume choke for a couple of seconds.
function inSmoke(r){
 for(const p of smoke)if(Math.abs(p.d-r.d)<p.r&&Math.abs(p.x-r.x)*1.44<p.r&&p.h-p.r<1.7)return true;
 return false
}
