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
const crossings=[72,332,507,1202,1395];
function traffic(){
 const list=[];
 function add(type,z,lane,speed=0){
  const dir=Math.random()<.5?-1:1;
  list.push({type,z,lane,d:z,home:lane,speed,dir,phase:Math.random()*6.28,live:false,seen:new Set(),id:list.length,age:0,lean:0})
 }
 for(const z of crossings)add('p',z,0);
 for(const z of [156,420,684,824,1010,1275,1462])add('t',z,Math.floor(Math.random()*4),-9);
 for(const z of [229,772,1126,1340])add('k',z,1.5,2.5);
 // The scooter changes both entry point and direction each race.
 for(const z of [365,603,940])add('s',z+Math.random()*25,1.5,3.25);
 for(const z of [285,552,1065])add('b',z,3,2.1);
 for(const z of [115,730,1310,1430])add('c',z,Math.floor(Math.random()*4));
 for(const z of [98,194,310,463,572,649,796,908,1088,1177,1245,1365,1492])add('+',z,Math.floor(Math.random()*4));
 return list
}
const warnings={p:'CROSSING!',t:'TRUCK!',s:'SCOOTER!',k:'SKATER!',b:'BUGGY!',c:'CRAB!'};
function laneAt(o,age){
 if(o.type==='p')return 1.5+o.dir*clamp((age-o.center)*.88,-2.32,2.32);
 if(o.type==='t'){
  const t=clamp((age-o.center+2.65)/1.65,0,1);
  return o.from+(o.home-o.from)*t*t*(3-2*t)+sin(t*2*Math.PI)*.32*o.dir
 }
 if(o.type==='s')return 1.5+o.dir*1.48*Math.tanh(1.9*sin(age*1.27+o.phase));
 if(o.type==='k')return 1.5+o.dir*1.36*sin(age*1.02+o.phase);
 return o.home
}
function approach(o,r){
 const gap=o.d-r.d;
 return gap/Math.max(2,r.v-o.speed)
}
function hitWidth(o){return o.type==='t'?.81:o.type==='p'?.44:.54}
function advanceTraffic(o,front,dt){
 if(!o.live&&front>=o.z-78*raceRate){
  o.live=true;
  o.center=clamp((o.z-player.d)/Math.max(8,player.v),3.6,8.5);
  o.from=o.home<2?3:0;
  o.d=o.z-o.speed*o.center
 }
 if(!o.live)return;
 o.age+=dt;o.d+=o.speed*dt;
 if(o.type==='t'&&!o.honk)o.center=o.age+approach(o,player);
 if(o.type==='t'&&!o.honk&&o.d-player.d<Math.max(67,(player.v+9)*3.25)){
  o.honk=true;o.center=o.age+approach(o,player);
  beep(136,.48,'sawtooth',86);beep(178,.44,'square',153)
 }
 if(o.type==='p'&&!o.walking){
  o.center=o.age+Math.max(2.55,approach(o,player))+.65*sin(o.phase);
  if(approach(o,player)<=warningLead+.05)o.walking=true
 }
 o.lane=laneAt(o,o.age);
 o.lean=clamp((laneAt(o,o.age+.08)-o.lane)*5,-1,1)
}
function predictedLane(o,r){return laneAt(o,o.age+approach(o,r))}


const reachByType={t:2.55,b:2.2,c:1.15,p:1.04,k:1.32,s:1.32};
function hazardReach(o){return reachByType[o.type]||.35}
