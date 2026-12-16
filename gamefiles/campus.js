"use strict";
// World axes: course along X, elevation Y, four parallel tracks along Z.
function makeStage(renderer){
 const T=THREE,scene=new T.Scene(),camera=new T.OrthographicCamera(-1,1,1,-1,.1,140);
 const ink=0x14132c,white=0xffffff,gold=0xffce22,ruby=0xeb2043,steel=0x8798be,cyan=0x28f8ff;
 const vec=(...a)=>new T.Vector3(...a),Y=vec(0,1,0);
 const colors=new Map(),shapes=new Map();
 const outline=new T.MeshBasicMaterial({color:0x110e29,side:T.BackSide});
 function material(c,flat=false){
  const id=c+'-'+flat;
  if(!colors.has(id))colors.set(id,flat?new T.MeshBasicMaterial({color:c}):new T.MeshStandardMaterial({color:c,roughness:c===steel?.25:c===ink?.58:.73,metalness:c===steel?.58:.04}));
  return colors.get(id)
 }
 const light=new T.DirectionalLight(0xffedd8,2.15);light.position.set(-4,8,4);scene.add(light,new T.HemisphereLight(0xfff5ff,0xb080eb,1.65));
 function add(parent,obj,x=0,y=0,z=0){parent.add(obj);obj.position.set(x,y,z);return obj}
 function bundle(p,...a){return add(p,new T.Group(),...a)}
 const ball=new T.SphereGeometry(1,20,14),cube=new T.BoxGeometry(),tube=new T.CylinderGeometry(1,1,1,10);
 function solid(p,geo,c,x,y,z,w,h,d,edge=false,flat=false){
  const m=add(p,new T.Mesh(geo,material(c,flat)),x,y,z);m.scale.set(w,h,d);
  if(edge&&!roadMode){let o=add(m,new T.Mesh(geo,outline));o.scale.set(1+.009/w,1+.009/h,1+.009/d)}
  return m
 }
 const orb=(p,c,x,y,z,w,h=w,d=w,e=false,flat=false)=>solid(p,ball,c,x,y,z,w,h,d,e,flat);
 const box=(p,c,x,y,z,w,h,d,e=false,flat=false)=>solid(p,cube,c,x,y,z,w,h,d,e,flat);
 function align(m,a,b){
  const v=vec(...b).sub(vec(...a));m.position.set(...a).addScaledVector(v,.5);
  m.scale.y=v.length();m.quaternion.setFromUnitVectors(Y,v.normalize());return m
 }
 function bar(p,c,a,b,r,e=false,depth=r){return align(solid(p,tube,c,0,0,0,r,1,depth,e),a,b)}
 function ring(p,c,x,y,z,r,t){
  const key=r+','+t;
  if(!shapes.has(key))shapes.set(key,new T.TorusGeometry(r,t,9,64));
  return add(p,new T.Mesh(shapes.get(key),material(c)),x,y,z)
 }
 const prints=new Map();
 function decal(p,str,x,y,z,w,h,fg='#fff',bg='',bill=false){
  let key=[str,fg,bg,bill].join('|');
  if(!prints.has(key)){
   const el=document.createElement('canvas');el.width=512;el.height=128;
   const ctx=el.getContext('2d');if(bg){ctx.fillStyle=bg;ctx.fillRect(0,0,512,128)}
   ctx.font='italic 1000 103px Arial';ctx.fillStyle=fg;ctx.textAlign='center';ctx.fillText(str,250,101,475);
   const map=new T.CanvasTexture(el);map.colorSpace=T.SRGBColorSpace;
   const opts={map,transparent:true,depthWrite:false,depthTest:!bill};
   prints.set(key,bill?new T.SpriteMaterial(opts):new T.MeshBasicMaterial(opts))
  }
  const m=add(p,bill?new T.Sprite(prints.get(key)):new T.Mesh(new T.PlaneGeometry(),prints.get(key)),x,y,z);
  m.scale.set(w,h,1);if(bill)m.renderOrder=10;return m
 }
 function shadow(p,w,d){return orb(p,0x303049,0,.016,0,w,.014,d,false,true)}
 function wheel(p,x,r,kind){
  const m=bundle(p,x,r,0),t=[.021,.03,.047][kind];
  ring(m,ink,0,0,0,r-t,t);ring(m,kind?0xc68950:0x374064,0,0,0,r-t*2,.009);
  ring(m,ink,0,0,0,r-t*2-.023,kind?.015:.025);
  const spokes=[];
  for(let i=0;i<18;i++){const a=i*Math.PI/9;spokes.push(0,0,i%2?.028:-.028,(r-2*t-.03)*cos(a),(r-2*t-.03)*sin(a),0)}
  const geo=new T.BufferGeometry();geo.setAttribute('position',new T.Float32BufferAttribute(spokes,3));
  add(m,new T.LineSegments(geo,new T.LineBasicMaterial({color:0x252642})));
  ring(m,steel,0,0,-.046,.072,.008);bar(m,steel,[0,0,-.067],[0,0,.067],.027);
  for(let k of [-1,1])box(m,white,0,k*(r-2*t-.02),.022,.092,.018,.006);
  return m
 }
 function cyclist(id,kind,breakable=false){
  const p=bundle(scene),frame=[0xf93338,0x00bb99,0xff9723,0x118bff][id],helmet=[0xe32138,0x21ceee,0xffbb16,0x6246f2][id];
  const mt=kind===2, aero=id===3&&!kind,R=mt?.373:.344,F=mt?.645:kind?.594:.56;
  const rear=wheel(p,-.43,R,kind),front=wheel(p,F,R,kind),bb=[0,.28,0],head=[F-.16,mt?.93:.87,0],low=[F-.115,.704,0],seat=[-.149,mt?.636:.79,0];
  const shade=shadow(p,1.16,.24);shade.position.x=-.19;
  shade.material=new T.MeshBasicMaterial({color:0x170f1d,transparent:true,opacity:.56,depthWrite:false});
  // Derailleur cage, jockey wheels and chain return.
  bar(p,ink,[-.43,R,.09],[-.375,.185,.09],.017);
  for(const [x,y] of [[-.425,.27],[-.375,.185]])ring(p,steel,x,y,.091,.027,.007);
  bar(p,steel,[-.375,.16,.09],[0,.18,.09],.004);
  if(!breakable)bar(p,white,[.032,.357,.041],[low[0]-.04,.69,.041],.005);
  const spider=bundle(p,0,.28,.085);
  for(let i=0;i<5;i++)bar(spider,ink,[0,0,0],[.094*cos(i*1.257),.094*sin(i*1.257),0],.012);

  bar(p,frame,bb,[-.193,.916,0],aero?.044:.032,true,.022);
  bar(p,ink,[-.175,.838,0],[-.21,.98,0],.022);
  orb(p,ink,-.217,.974,0,.136,.024,.068);
  function frameTube(a,b,r,depth=r){
   if(!breakable)return bar(p,frame,a,b,r,true,depth);
   const cut=[.12,a[1]+(b[1]-a[1])*(.12-a[0])/(b[0]-a[0]),0];
   bar(p,frame,a,cut,r,true,depth);bar(p,frame,cut,b,r,true,depth)
  }
  frameTube(seat,head,.025);frameTube(bb,low,aero?.055:.043,.024);
  bar(p,frame,low,head,.042,true);
  if(!breakable)decal(p,aero?'FACTOR':'PV',.213,.497,.035,.41,.083,'#11152b').rotation.z=.76;
  for(let k of [-1,1]){
   const ax=[-.43,R,k*.055],toe=[F,R,k*.052];
   bar(p,frame,ax,bb,.016);bar(p,frame,ax,[-.12,mt?.63:.661,k*.015],.014);
   bar(p,frame,toe,[low[0],low[1],k*.029],mt?.032:.021,true);
   if(mt)bar(p,steel,[F-.08,.57,k*.049],[F-.13,.75,k*.04],.021);
   bar(p,ink,[F-.035,.917,0],[F-.035,.917,k*.195],.014);
   if(!mt){
    const hook=[[F-.035,.917],[F+.057,.904],[F+.08,.846],[F+.047,.79],[F-.026,.782]];
    for(let j=1;j<hook.length;j++)bar(p,ink,[...hook[j-1],k*.195],[...hook[j],k*.195],.015)
   }
  }
  bar(p,ink,head,[F-.035,.917,0],.02);
  bar(p,white,[.012,.434,0],[.144,.577,0],.039);bar(p,ruby,[.125,.557,0],[.154,.592,0],.031);
  ring(p,ink,0,.28,.079,.096,.014);ring(p,steel,-.43,R,.073,.052,.014);
  for(let k of [-1,1])bar(p,ink,[-.43,R+k*.056,.08],[0,.28+k*.1,.08],.005);
  const parts=breakable?p.children.slice():null;
  const kit=[white,0x0b948b,0xff8b28,0x946bea][id],build=[1,.91,1.04,1.11][id];
  const skin=[0xe9a170,0xcf7f50,0xfbb78a,0xe79a65][id],torso=bundle(p,-.185,1.055,0);
  orb(torso,ink,0,0,0,.152,.115,.15,true);
  // Cross sections run from the waist through the shoulder blades.
  const profile=[[.11,.104],[.17,.128],[.29,.113],[.43,.143],[.53,.155],[.585,.112],[.60,.067]];
  const jersey=new T.LatheGeometry(profile.map(([x,r])=>new T.Vector2(r,x)),18);
  jersey.rotateZ(-Math.PI/2);
  solid(torso,jersey,kit,0,0,0,1,build,1.21*build);
  orb(torso,ink,.085,0,0,.114,.128,.157);
  for(let k of [-1,1])orb(torso,kit,.507,0,k*.125,.098,.094,.084);
  for(const [i,c] of [ink,gold,ruby].entries())bar(torso,c,[.154+i*.029,0,0],[.183+i*.029,0,0],.145);
  // Rolled pocket seams, piping and reflective trim on the back of the kit.
  for(let k of [-1,1]){
   bar(torso,ink,[.22,.087,k*.105],[.51,.115,k*.107],.005);
   bar(torso,white,[.48,.069,k*.17],[.56,.066,k*.177],.008);
   orb(torso,kit,.256,.109,k*.066,.057,.022,.063);
  }
  const backNumber=decal(torso,String(21+id),.355,.154*build,0,.185,.139,'#07162b','#fffaec');
  backNumber.rotation.order='YXZ';backNumber.rotation.y=-Math.PI/2;backNumber.rotation.x=-Math.PI/2;
  decal(torso,'PAXVELO',.408,.033,.181,.36,.098,'#101223');
  bar(torso,skin,[.562,.03,0],[.672,.089,0],.078);
  const face=bundle(torso,.72,.094,0);
  face.scale.setScalar([.81,.76,.78,.82][id]);
  bar(face,ink,[-.12,.105,.133],[.012,-.145,.106],.009);
  bar(face,ink,[.077,.042,.152],[.012,-.145,.106],.009);
  if(id===1||id===3)orb(face,0x452828,-.143,.003,0,.056,.073,.123);
  bar(face,white,[-.13,.16,.144],[.107,.142,.129],.013);

  orb(face,skin,0,0,0,.152,.166,.141,true);
  orb(face,ink,-.069,.019,0,.13,.138,.15);
  orb(face,skin,-.044,-.028,.137,.041,.048,.024,true);
  orb(face,helmet,-.032,.108,0,.229,.132,.175,true);
  for(let k=-2;k<=2;k++){
   const a=k*.35;
   orb(face,0x171928,-.03-.218*cos(a),.119,.158*sin(a),.024,.049,.014).rotation.z=-.32;
  }
  bar(face,white,[-.253,.089,-.054],[-.253,.089,.054],.008);
  for(let k=-1;k<=1;k++)orb(face,ink,-.05,.216-Math.abs(k)*.029,k*.086,.113,.027,.024);
  orb(face,ink,.093,.028,0,.099,.071,.156,true);
  orb(face,0x109add,.118,.037,.089,.075,.049,.066);
  bar(face,white,[.103,.061,.155],[.15,.045,.153],.007);
  orb(face,skin,.154,-.037,0,.035,.022,.035);
  bar(face,ink,[.089,-.095,.096],[.138,-.08,.049],.008);
  if(id===0||id===2)orb(face,0x582f39,.047,-.132,0,.092,.045,.08);
  const legs=[-1,1].map(k=>{
   const limb=(c,r,t=.8)=>{
    const shape=[[.86,-.5],[1.01,-.32],[1,-.15],[(1+t)*.52,.09],[t,.38],[t*.92,.5]];
    const geo=new T.LatheGeometry(shape.map(([radius,y])=>new T.Vector2(radius,y)),12);
    return solid(p,geo,c,0,0,0,r*build,1,r*build)
   };
   const shoe=orb(p,white,0,0,0,.131,.044,.054,true);
   box(shoe,ink,0,-.68,0,1.7,.27,1.52);
   orb(shoe,ink,.15,.58,k*.65,.12,.24,.21);
   return {k,thigh:limb(ink,.102,.73),quad:limb(skin,.074),band:limb(kit,.082,1),calf:limb(skin,.055),sock:limb(white,.048),crank:limb(ink,.014),
    shoe,knee:orb(p,skin,0,0,0,.069),sleeve:limb(kit,.082),arm:limb(skin,.052),wrist:limb(skin,.043),hand:orb(p,ink,F+.028,.925,k*.195,.055)}
  });
  const shield=ring(p,cyan,.07,.83,0,1.08,.018);
  const tag=decal(p,id===chosen?'▼':rows[id].name.toUpperCase(),0,1.99,0,id===chosen?.52:.77,.24,id===chosen?'#ffda37':'#fff',id===chosen?'':'#17172b',true);
  if(breakable){tag.visible=shield.visible=false;return {p,parts,torso,face,legs,rear,front,shade}}
  return {p,move(r){
   const fatigue=clamp(1-r.energy/35,0,1);
   const drive=r.attack, sway=drive*cos(r.phase), forward=.103*drive-.09*r.throwBike;
   spider.rotation.z=-r.phase;
   tag.position.y=1.93-.12*drive;
   shade.scale.x=1.15+.14*drive;
   const lift=r.v>.2?1:0;
   const tuck=(mt?.68:.49)-.27*drive-.18*r.tuck-.09*fatigue+.017*sin(clock*4+id)*lift+.35*r.salute;
   p.rotation.x=.093*sway+r.lean;
   torso.rotation.x=-.11*sway;
   torso.rotation.z=tuck;face.rotation.z=-tuck-.11;
   torso.position.set(-.185+forward,1.034+.094*drive-.035*r.throwBike+(.009+.01*drive)*sin(2*r.phase),-.11*sway);
   rear.rotation.z=front.rotation.z=-r.d/R;
   shield.visible=!!r.pool;tag.visible=roadMode?r!==player&&r.d>=player.d-1&&r.d-player.d<20:r===player||clock<0;
   for(const {k,thigh,quad,band,hand,calf,sock,crank,shoe,knee,sleeve,arm,wrist} of legs){
    const x=.17*k*cos(r.phase),y=.28-.17*k*sin(r.phase),z=k*.115;
    const hip=[torso.position.x,torso.position.y,z+torso.position.z],ankle=[x-.067,y+.064,z],dx=ankle[0]-hip[0],dy=ankle[1]-hip[1],len=Math.hypot(dx,dy);
    const bend=Math.sqrt(Math.max(.0001,.473**2-len*len/4))/len;
    const mid=[hip[0]+dx/2-dy*bend,hip[1]+dy/2+dx*bend,z+torso.position.z*.5];
    const shin=mid.map((v,i)=>v*.35+ankle[i]*.65);
    knee.position.set(...mid);shoe.position.set(x-.014,y+.035,z);
    shoe.rotation.z=-.11-.18*k*cos(r.phase)-.12*drive;
    const hem=hip.map((v,i)=>v*.32+mid[i]*.68);
    align(thigh,hip,hem);align(quad,hem,mid);
    align(band,hip.map((v,i)=>v*.37+mid[i]*.63),hem);
    align(calf,mid,shin);align(sock,shin,ankle);align(crank,[0,.28,z],[x,y,z]);
    const shoulder=[torso.position.x+.527*cos(tuck),torso.position.y+.527*sin(tuck),k*.126+torso.position.z],elbow=[.38+forward*.56,1.06-.07*r.tuck+.035*k*sway+(mt?.085:0),k*.19],cuff=shoulder.map((v,i)=>v*.47+elbow[i]*.53);
    align(sleeve,shoulder,cuff);align(arm,cuff,elbow);const grip=mt?0:drive;
    const fist=[F+.028-.02*grip-.48*r.salute,.925-.13*grip+1.1*r.salute,k*(.195+.18*r.salute)];
    hand.position.set(...fist);align(wrist,elbow,fist)
   }
  }}
 }

 function obstacle(type){
  const p=bundle(scene),body=bundle(p),lime=0x3cff95,skin=0xffaf73;
  const motion=[];
  shadow(p,type==='t'?1.64:.43,.24);
  if(type==='t'){
   box(body,ruby,0,.72,0,3.2,.6,1.03,true);
   box(body,ruby,-.21,1.17,0,1.35,.65,1,true);
   box(body,0x74dfff,-.21,1.22,0,1.18,.4,1.02);
   box(body,ink,-.18,1.21,0,.065,.5,1.05);
   box(body,steel,-1.59,.49,0,.23,.19,1.15);
   box(body,gold,-1.51,.78,0,.25,.15,1.08);
   box(body,ink,0,.43,0,3.18,.12,1.08);
   box(body,0x263046,-.21,1.23,.522,1.14,.38,.03);
   box(body,0x8bb9cb,-.24,1.29,.545,1.06,.19,.025);
   box(body,ink,-.19,1.22,.564,.055,.41,.03);
   box(body,white,-.31,.926,.54,.16,.033,.035);
   box(body,0x811326,.86,1.04,0,1.42,.09,1.08);
   box(body,ink,-1.57,.67,0,.12,.25,.79);
   box(body,white,-1.595,.84,.47,.085,.13,.17,false,true);
   box(body,gold,1.58,.78,.48,.07,.22,.09);
   bar(body,ink,[-.73,1.08,.5],[-.8,1.17,.68],.026);
   box(body,ink,-.8,1.17,.7,.17,.11,.07);
   for(const k of [-1,1]){
    const tire=bundle(body,k*1.04,.365,.54);
    ring(tire,ink,0,0,0,.273,.09);ring(tire,steel,0,0,.054,.178,.036);
    orb(tire,ink,0,0,0,.175,.175,.064);orb(tire,steel,0,0,.08,.065);
    for(let j=0;j<3;j++)box(tire,steel,0,0,.074,.32,.035,.028).rotation.z=j*Math.PI/3;
    motion.push(t=>tire.rotation.z=t*14)
   }
   motion.push((t,o)=>{body.position.y=.012*sin(t*19);body.rotation.z=-o.lean*.036});
   decal(body,'CRAB EXPRESS',.77,.81,.526,1.41,.28);
   orb(body,0xff4c28,.91,1.22,0,.33,.22,.38,true);
   for(const k of [-1,1])orb(body,ruby,.91+k*.37,1.4,0,.15,.16,.16,true);
  }else if(type==='?'||type==='+'){
   if(type==='?'){box(body,0xff3580,0,.57,0,.62,.54,.34,true);ring(body,ink,0,.83,0,.14,.034);decal(body,'?',0,.58,.18,.58,.54)}
   else{bar(body,gold,[0,.23,0],[0,.84,0],.17,true);bar(body,white,[0,.84,0],[0,.97,0],.11);bar(body,ruby,[0,.47,0],[0,.59,0],.174)}
  }else if(type==='c'){
   orb(body,ruby,0,.23,0,.36,.21,.25,true);
   for(const k of [-1,1]){orb(body,white,k*.12,.39,.13,.078);orb(body,ink,k*.12,.4,.2,.033);orb(body,ruby,k*.41,.32,0,.138,.13,.13,true);for(let j=0;j<3;j++)bar(body,ruby,[k*.19,.19,0],[k*(.24+j*.1),.02,.15],.028)}
   for(const k of [-1,1]){
    const claw=bundle(body,k*.41,.35,0);
    for(const j of [-1,1])bar(claw,ruby,[0,0,0],[j*.083,.15,0],.044);
    motion.push(t=>claw.rotation.z=.48*sin(t*8+k))
   }
   motion.push(t=>{body.position.y=.026*Math.abs(sin(t*11));body.rotation.z=.09*sin(t*10)});
  }else if(type==='b'){
   box(body,ink,-.51,.76,0,1.06,1.04,.7,true);box(body,steel,-.51,1,0,1.08,.32,.71);
   ring(body,ink,-.51,.37,.39,.33,.04);orb(body,0x864326,.51,.77,0,.58,.26,.28,true);
   bar(body,0x864326,[.82,.77,0],[1.04,1.29,0],.16);orb(body,0xb96639,1.14,1.31,0,.23,.15,.14,true);
   bar(body,ink,[-.38,.58,.29],[.74,.65,.29],.025);
   bar(body,ink,[.88,1.32,0],[.77,.84,0],.074);
   orb(body,ink,1.18,1.36,.13,.033);
   for(const k of [-1,1])bar(body,0x623020,[1.03,1.39,.08*k],[.99,1.57,.1*k],.045);
   const hub=bundle(body,-.51,.37,.39);
   for(let j=0;j<7;j++)box(hub,steel,0,0,0,.65,.017,.025).rotation.z=j*Math.PI/7;
   motion.push(t=>hub.rotation.z=-t*5.7);
   for(const k of [-1,1])for(const j of [-1,1]){
    const leg=bundle(body,.51+k*.34,.74,j*.15);
    bar(leg,0x623020,[0,0,0],[0,-.65,0],.058);
    box(leg,ink,.02,-.676,0,.144,.1,.1);
    motion.push(t=>leg.rotation.z=k*j*.43*sin(t*7))
   }
  }else{
   const walk=type==='p',scoot=type==='s',c=walk?gold:scoot?lime:0xfb4fb9;
   if(!walk){
    box(body,c,0,.14,0,1,.07,.24,true);
    for(let k of [-1,1])orb(body,ink,k*.38,.088,.07,.09,.09,.06);
    if(scoot)bar(body,ink,[.4,.17,0],[.51,1.07,0],.035)
   }
   const torso=bundle(body,0,.75,0);
   orb(torso,c,0,.21,0,.195,.31,.155,true);
   orb(torso,skin,.045,.65,0,.157,.185,.148,true);
   orb(torso,ink,.11,.68,0,.135,.05,.155);
   orb(torso,c,.015,.79,0,.194,.105,.166,true);
   box(torso,ink,.16,.78,0,.175,.026,.3);
   if(walk)box(torso,0x275383,-.164,.21,0,.155,.36,.27,true);
   if(scoot)bar(body,ink,[.51,1.07,-.22],[.51,1.07,.22],.024);
   motion.push(t=>{
    torso.position.y=.74+.034*Math.abs(sin(t*7));
    torso.rotation.z=walk?-.08:scoot?-.24:-.21+.14*sin(t*4);
    if(!walk)body.rotation.z=(scoot?.024:.115)*sin(t*4)
   });
   for(const k of [-1,1]){
    const limb=(color,r)=>bar(body,color,[0,0,0],[0,1,0],r);
    const thigh=limb(ink,.079),shin=limb(0x333d54,.058),arm=limb(c,.055),forearm=limb(skin,.043);
    const shoe=orb(body,white,0,0,0,.115,.053,.07,true);
    motion.push(t=>{
     const stride=k*sin(t*7),z=k*.105;
     const step=walk?stride:scoot&&k<0?sin(t*5):0;
     const foot=[walk?.29*step:k*.235+.16*step,walk?.056+.12*Math.max(0,k*cos(t*7)):.23-.13*Math.max(0,step),z];
     const knee=[.115+foot[0]*.47,.43+.055*step,z];
     shoe.position.set(...foot);
     align(thigh,[0,torso.position.y,z],knee);align(shin,knee,foot);
     const elbow=[walk?-.19*stride:scoot?.26:k*.29,.91+.048*stride,z*1.75];
     align(arm,[.066,torso.position.y+.35,z],elbow);
     align(forearm,elbow,scoot?[.51,1.07,z*1.8]:walk?[.1-.32*stride,.76,z*1.6]:[k*.49,1.07+.12*stride,z*2])
    })
   }
   if(scoot)decal(body,'BRO',0,.94,.19,.38,.17,'#121125')
  }
  return {p,body,motion}
 }
 const road=bundle(scene);
 box(road,0x625c79,0,-.115,0,100,.2,18.4,false,true);
 for(const k of [-1,1]){
  box(road,0xffe69e,0,0,k*8.92,100,.02,.12);
  box(road,0x92804a,0,-.13,k*10,100,.19,1.62);
  box(road,white,0,.01,k*9.26,100,.09,.15)
 }
 const marks=Array.from({length:27},()=>[-4.55,0,4.55].map(z=>box(road,z?white:gold,0,.004,z,1.47,.014,.084)));
 // A repeating grain and angled patches of shade scroll with the wheels.
 const pavement=document.createElement('canvas');pavement.width=pavement.height=512;
 const brush=pavement.getContext('2d');
 brush.fillStyle='#56505a';brush.fillRect(0,0,512,512);
 let seed=41;
 function rand(){seed=seed*16807%2147483647;return seed/2147483647}
 for(let i=0;i<36000;i++){
  brush.fillStyle=i%2?'#fddab21a':'#100f2426';
  brush.fillRect(rand()*512,rand()*512,rand()*4,1)
 }
 for(let i=0;i<800;i++){
  const y=rand()*512;
  brush.fillStyle='#16173213';
  brush.fillRect((y*.45+rand()*150)%512,y,rand()*90,6)
 }
 const asphalt=new T.CanvasTexture(pavement);
 asphalt.colorSpace=T.SRGBColorSpace;asphalt.wrapS=asphalt.wrapT=T.RepeatWrapping;asphalt.repeat.set(6,1);
 road.children[0].material=new T.MeshBasicMaterial({map:asphalt});
 const crowd=[];
 for(const marker of [250,780,finish]){
  const stand=bundle(scene);
  for(let i=0;i<15;i++){
   const x=i*.67-5,h=1.17+rand()*.35;
   const fan=bundle(stand,x,0,-9.65-rand()*.6);
   bar(fan,ink,[0,0,0],[0,.84,0],.14);
   bar(fan,[ruby,white,0x26788a,gold,ink][i%5],[0,.78,0],[0,h,0],.19);
   orb(fan,0xc77e56,0,h+.17,0,.14,.17,.15);
   for(let side of [-1,1])bar(fan,0xd79668,[0,h-.11,0],[side*.32,h+rand()*.47,0],.048)
  }
  batch(stand);crowd.push({marker,stand})
 }
 const lines=[...gates.map(g=>g.at),finish,...crossings].map((d,i)=>{
  const p=bundle(scene);
  for(let j=0;j<16;j++)box(p,i>2?white:[ruby,gold,white,ink][j%4],0,.02,j*1.12-8.4,i>2?.89:.35,.02,i>2?.72:1.13);
  if(i<=2)decal(p,i===2?'FINISH':i?'SPRINT':'KOM',0,1,-8.7,2.4,.58,'white','#e2203a',true);
  return {p,d}
 });
 const alarm=Array.from({length:4},(_,i)=>box(scene,0xff4653,0,.029,(i-1.5)*4.55,1.4,.015,2.5,false,true));
 const particles=Array.from({length:16},(_,i)=>box(scene,[gold,ruby,white][i%3],0,0,0,.074,.074,.074));
 // Batch rigid parts that share a local coordinate system.
 function batch(root){
  root.updateMatrixWorld(true);
  const inv=root.matrixWorld.clone().invert(),sets=new Map();
  root.traverse(m=>{
   if(!m.isMesh)return;
   const key=m.geometry.uuid+m.material.uuid;
   if(!sets.has(key))sets.set(key,[]);
   sets.get(key).push(m)
  });
  for(const parts of sets.values()){
   if(parts.length<3)continue;
   const batch=new T.InstancedMesh(parts[0].geometry,parts[0].material,parts.length);
   parts.forEach((m,i)=>{batch.setMatrixAt(i,new T.Matrix4().multiplyMatrices(inv,m.matrixWorld));m.removeFromParent()});
   root.add(batch)
  }
 }
 lines.forEach(({p})=>batch(p));
 // World-space roadside details at three depths. Keep foreground below the lanes.
 const layers=[];
 function layer(count,spacing,rate,z,draw){
  for(let i=0;i<count;i++){
   const root=bundle(scene,0,0,z);
   draw(root,i);batch(root);
   layers.push({root,spacing,rate,i,period:spacing*count})
  }
 }
 layer(9,5.6,.34,-11.3,(tree,i)=>{
  const bark=0x503428,h=3.3+rand()*1.5;
  bar(tree,bark,[0,-.45,0],[.14,h,0],.116);
  for(let j=-1;j<=1;j++){
   bar(tree,bark,[.08,h*.52,0],[j*.82,h-.18,.1],.056);
   for(let n=0;n<4;n++)orb(tree,[0x35482c,0x686321,0xb27925,0x924620][(i+n)%4],j*.78+rand()*.44,h+rand()*.7-.4*Math.abs(j),0,.67,.56,.58)
  }
 });
 layer(16,2.7,.78,-9.58,(post,i)=>{
  box(post,0x653e2f,0,.32,0,.08,.66,.1);
  for(const y of [.25,.52])box(post,0x855339,1.35,y,0,2.72,.067,.07);
  box(post,0xf9bf65,0,.67,0,.1,.035,.12)
 });
 layer(21,2.1,1.38,10.6,(grass,i)=>{
  for(let k=0;k<8;k++)bar(grass,[0x8b752f,0x464920,0xd99a3c][k%3],[k*.12,-.16,0],[k*.12-.09,rand()*.36,0],.044);
  if(i%3===0){
   box(grass,white,0,.23,0,.11,.64,.14);
   box(grass,ruby,0,.4,.075,.108,.09,.01)
  }
 });
 const wake=bundle(scene);
 const rails=[-1,1].map(k=>box(wake,cyan,0,.06,k*.31,1,.015,.024,false,true));
 const pulse=box(wake,white,0,.067,0,.033,.015,.58,false,true);
 const fleet=new Map(),pool=new Map();
 const loop=(v,n)=>((v%n)+n)%n-n/2;
 // The chase view uses metres in all three axes. Rebase around the rider
 // each frame, sampling the course bearing and elevation ahead.
 function makeChase(){
  const world=new T.Scene(),cam=new T.PerspectiveCamera(56,1,.075,145);
  world.fog=new T.Fog(0xe4d6c1,26,105);
  const sunlight=new T.DirectionalLight(0xffe2b4,1.48);
  sunlight.position.set(17,14,-13);sunlight.target.position.x=9;
  sunlight.castShadow=true;
  Object.assign(sunlight.shadow.camera,{left:-18,right:18,top:18,bottom:-18,near:.5,far:56});
  sunlight.shadow.camera.updateProjectionMatrix();
  sunlight.shadow.mapSize.set(1024,1024);sunlight.shadow.bias=-.00035;sunlight.shadow.normalBias=.022;
  if(renderer.shadowMap){renderer.shadowMap.enabled=true;renderer.shadowMap.type=T.PCFSoftShadowMap}
  world.add(sunlight,sunlight.target,new T.HemisphereLight(0xfffafa,0xada18a,1.26));
  function photo(id){
   const image=$(id),tex=new T.Texture(image);
   tex.colorSpace=T.SRGBColorSpace;
   if(image.complete)tex.needsUpdate=true;
   else image.addEventListener('load',()=>tex.needsUpdate=true);
   return tex
  }
  const asphaltMap=photo('#roadPhoto');
  asphaltMap.wrapS=asphaltMap.wrapT=T.MirroredRepeatWrapping;
  asphaltMap.anisotropy=4;
  const turf=document.createElement('canvas');turf.width=turf.height=512;
  const grassBrush=turf.getContext('2d');
  grassBrush.fillStyle='#818249';grassBrush.fillRect(0,0,512,512);
  for(let i=0;i<45000;i++){
   grassBrush.fillStyle=['#c4b55880','#41492980','#d5c98777','#38522599'][i%4];
   grassBrush.fillRect(rand()*512,rand()*512,1+rand()*2,1+rand()*7)
  }
  const grassMap=new T.CanvasTexture(turf);grassMap.colorSpace=T.SRGBColorSpace;
  grassMap.wrapS=grassMap.wrapT=T.RepeatWrapping;

  const count=251;
  const strips=[];
  function ribbon(left,right,tint,lift=0,map=null){
   const geo=new T.BufferGeometry(),uv=[],indices=[];
   const pos=new T.BufferAttribute(new Float32Array(count*6),3);
   for(let i=0;i<count;i++){
    uv.push(0,i/16,Math.abs(right-left)/8,i/16);
    const a=i*2;
    if(i)indices.push(a-2,a-1,a,a,a-1,a+1)
   }
   geo.setAttribute('position',pos);geo.setAttribute('uv',new T.Float32BufferAttribute(uv,2));geo.setIndex(indices);
   const normal=new T.BufferAttribute(new Float32Array(count*6),3);
   for(let i=0;i<count*2;i++)normal.setXYZ(i,0,1,0);
   geo.setAttribute('normal',normal);
   const surface=new T.MeshStandardMaterial({color:tint,map,side:T.DoubleSide,roughness:map===asphaltMap?.82:.93});
   const mesh=add(world,new T.Mesh(geo,surface));
   mesh.receiveShadow=true;
   mesh.frustumCulled=false;
   strips.push({pos,left,right,lift})
  }
  ribbon(-4,4,0xb9bfd0,0,asphaltMap);
  // Use moving, narrow sky reflections across the tidal water.
  const waterTexture=asphaltMap.clone();
  waterTexture.repeat.set(.54,5);
  ribbon(-85,-6,0x6d9cb0,-.23,waterTexture);
  const river=world.children[world.children.length-1];
  river.material.onBeforeCompile=shader=>{
   shader.fragmentShader=shader.fragmentShader.replace('#include <map_fragment>',`
    vec3 wave=texture2D(map,vMapUv).rgb;
    float shine=smoothstep(.085,.33,wave.r);
    float glint=pow(max(0.,dot(normalize(vViewPosition),normalize(vec3(-.72,.18,.68)))),32.);
    diffuseColor.rgb=mix(vec3(.042,.128,.177),vec3(.37,.57,.65),shine);
    diffuseColor.rgb+=vec3(1.,.72,.32)*glint*(.2+3.*shine);
   `);
  };
  // Close the shoreline between the turf and water.
  ribbon(-6.35,-5.87,0x756348,-.19);
  ribbon(-6,-4,0xe9efc2,-.04,grassMap);ribbon(4,86,0xe9efc2,-.04,grassMap);
  for(const k of [-1,1]){
   ribbon(3.68*k,3.79*k,0xfff4d8,.014);
   ribbon(.055*k,.118*k,0xeeb94a,.015);
   ribbon(4*k,4.36*k,0xb8a07b,.005)
  }
  // Bake rigid scenery into one vertex-coloured mesh per reusable object.
  function bake(root){
   root.updateMatrixWorld(true);
   const points=[],shades=[],normals=[],v=vec(),matrix=new T.Matrix3();
   root.traverse(m=>{
    if(!m.isMesh)return;
    const g=m.geometry,attr=g.attributes,c=m.material.color;
    matrix.getNormalMatrix(m.matrixWorld);
    for(let i=0;i<(g.index?g.index.count:attr.position.count);i++){
     const j=g.index?g.index.getX(i):i;
     v.fromBufferAttribute(attr.position,j).applyMatrix4(m.matrixWorld);points.push(v.x,v.y,v.z);
     v.fromBufferAttribute(attr.normal,j).applyNormalMatrix(matrix);normals.push(v.x,v.y,v.z);
     shades.push(c.r,c.g,c.b)
    }
   });
   const geo=new T.BufferGeometry();
   for(const [key,data] of [['position',points],['normal',normals],['color',shades]])geo.setAttribute(key,new T.Float32BufferAttribute(data,3));
   return new T.Mesh(geo,new T.MeshLambertMaterial({vertexColors:true,side:T.DoubleSide}))
  }
  function model(draw){const p=new T.Group();draw(p);return bake(p)}
  const bark=0x67432a,cream=0xffefce,roof=0x403947;
  const foliage=photo('#treePhoto');
  const oak=[0xffffff,0xd9eecc,0xffddb4].map((color,i)=>{
   const tree=new T.Group();
   const leaves=new T.MeshBasicMaterial({map:foliage,color,side:T.DoubleSide,alphaTest:.39});
   const plane=new T.PlaneGeometry(9,9);
   const crown=add(tree,new T.Mesh(plane,leaves),0,4.43,0);
   crown.rotation.y=-Math.PI/2;
   crown.castShadow=true;
   // Keep a solid trunk below the leaf canopy when passing at close range.
   const trunk=solid(tree,new T.CylinderGeometry(.135,.31,3.42,10),bark,0,1.65,0,1,1,1);
   trunk.castShadow=true;
   return tree
  });
  const fence=model(p=>{
   for(let j=0;j<3;j++)box(p,bark,j*2,.51,0,.135,1.04,.135);
   for(const y of [.42,.82])box(p,0x9e7347,3,y,0,6.06,.105,.105)
  });
  const pier=model(p=>{
   box(p,bark,0,.06,0,1.96,.16,10);
   for(let i=-4;i<=4;i+=2)for(let k of [-1,1])bar(p,bark,[k*.9,-1,i],[k*.9,.61,i],.086)
  });
  const boat=model(p=>{
   orb(p,cream,0,0,0,2.8,.48,.94);
   bar(p,ink,[0,0,0],[0,6.1,0],.046);
   for(let k of [-1,1]){
    const sail=new T.BufferGeometry();
    sail.setAttribute('position',new T.Float32BufferAttribute([k*.1,.8,0,k*2.15,.8,.43,k*.1,k<0?5.9:4.7,0],3));
    sail.computeVertexNormals();add(p,new T.Mesh(sail,material(k<0?cream:0xffb95c)))
   }
  });
  function farm(church){return model(p=>{
   box(p,church?0x9d4c35:0xb9392c,0,2.1,0,9,4.2,5);
   for(let k of [-1,1]){
    box(p,roof,0,4.91,k*1.38,9.6,.21,3.36).rotation.x=k*.57;
    for(let i=-3;i<4;i+=2){
     box(p,cream,i,2.25,k*2.52,1.1,2.23,.08);
     box(p,0x30405b,i,2.25,k*2.58,.82,1.94,.075);
     box(p,cream,i,2.25,k*2.65,.086,2,.05)
    }
   }
   box(p,cream,-4.62,2,0,.35,4,3);
   box(p,bark,-4.84,1.59,0,.16,3.16,2.25);
   if(church){
    box(p,cream,-3.3,5,0,2.05,5,2.05);
    box(p,roof,-3.3,7.62,0,2.4,.21,2.4);
    solid(p,new T.ConeGeometry(1.54,4.4,4),roof,-3.3,9.82,0,1,1,1).rotation.y=.785;
    for(const k of [-1,1])box(p,ink,-3.3,6.59,k*1.045,.62,1.14,.06);
    box(p,ink,-4.34,6.59,0,.06,1.14,.62)
   }
  })}
  const chapel=farm(true),barn=farm(false);
  const field=model(p=>{
   for(let j=0;j<12;j++)box(p,j%2?0xa4913a:0x978637,0,.06,j*1.6,12,.27,.84)
  });
  const grass=model(p=>{
   for(let i=0;i<140;i++){
    const x=rand()*5,z=rand()*1.1-.55,h=.1+rand()*.35;
    const blade=new T.BufferGeometry();
    blade.setAttribute('position',new T.Float32BufferAttribute([x,-.03,z,x+.028,-.03,z+.023,x+.2*rand()-.1,h,z+.1],3));
    blade.computeVertexNormals();add(p,new T.Mesh(blade,material([0x666735,0x998e43,0x4f642b][i%3])))
   }
  });
  const props=[];
  function place(template,at,z,scale=1){
   const m=template.clone();m.scale.setScalar(scale);
   if(m.isMesh){m.castShadow=z>0||z===-10.8;m.receiveShadow=true}
   props.push({m,at,z});world.add(m)
  }
  for(let i=0;i<10;i++)place(i===0?chapel:barn,34+i*167,14+i%3*3);
  place(chapel,1504,15);
  // Recycle roadside objects in anchored sections without moving the course.
  function scatterLine(list,spacing,z,count){
   for(let i=0;i<count;i++){
    place(list[i%list.length],spacing*i,z,list===oak?.76+rand()*.44:1);
    props[props.length-1].period=spacing*count
   }
  }
  scatterLine(oak,11,6.9,12);scatterLine(oak,22,-5.65,6);
  scatterLine([boat],32,-22,5);scatterLine([pier],41,-10.8,4);
  scatterLine([grass],5,-5.12,21);scatterLine([fence],6,5.15,21);
  scatterLine([field],12,8.4,11);
  scatterLine(oak,13,25,10);
  const arches=[...gates,{at:finish,name:'FINISH'}].map(({at,name},i)=>{
   const p=bundle(world);
   for(const k of [-1,1]){
    box(p,ink,0,2.52,k*4.08,.56,5.04,.48);
    box(p,i===1?gold:ruby,0,1.3,k*4.08,.58,2.5,.5)
   }
   box(p,ink,0,4.91,0,.54,1.16,8.7);
   const sign=decal(p,name.toUpperCase(),-.29,4.9,0,5.12,.88);
   sign.rotation.y=-Math.PI/2;
   for(let j=0;j<24;j++)box(p,j%2?white:ink,0,.031,j/3-3.83,.31,.028,.333);
   batch(p);return {p,at}
  });
  const cyclists=new Map();
  return ()=>{
   const d=player.d,aspect=innerWidth/innerHeight;
   const bend=roadCurve(d),base=roadHeight(d);
   const height=x=>roadHeight(d+x)-base;
   const side=x=>bend(x);
   function anchor(p,x,z){
    p.position.set(x,height(x),z+side(x));
    p.rotation.y=-Math.atan((side(x+.5)-side(x-.5)));
    p.rotation.z=Math.atan(height(x+.5)-height(x-.5))
   }
   for(let j=0;j<count;j++){
    const x=j*.5-10,y=height(x),z=side(x);
    for(const s of strips){
     s.pos.setXYZ(j*2,x,y+s.lift,z+s.left);s.pos.setXYZ(j*2+1,x,y+s.lift,z+s.right)
    }
   }
   for(const s of strips)s.pos.needsUpdate=true;
   waterTexture.offset.y=(d+clock*.16)*5/8;
   asphaltMap.offset.y=(d%16)/8;grassMap.offset.y=(d%8)/8;
   for(const {m,at,z,period} of props){
    const x=period?((at-d+12)%period+period)%period-12:at-d;
    const tidal=d+x<290||d+x>1150;
    m.visible=x>=-10&&x<108&&(z>-8||tidal);
    if(!m.visible)continue;
    anchor(m,x,z);
    if(m.isGroup){
     m.rotation.z=0;
     m.rotation.y=Math.atan2(m.position.z-cam.position.z,m.position.x+5.5)
    }
    if(z===-22){m.position.y-=.23+.08*sin(clock+at);m.rotation.y-=.83}


    if(z===5.15)m.rotation.y=-Math.atan((side(x+6)-side(x))/6)
   }
   for(const {p,at} of arches){p.visible=at-d<104&&at-d>-8;if(p.visible)anchor(p,at-d,0)}
   for(const obj of cyclists.values())obj.p.visible=false;
   for(const r of rows){
    const kind=r===player?bike:0,key=[r.id,chosen,kind].join('/');
    if(!cyclists.has(key)){
     const obj=cyclist(r.id,kind);
     obj.p.traverse(m=>{
      if(m.isMesh&&m.material.isMeshStandardMaterial){
       m.castShadow=true;m.receiveShadow=true
      }
     });
     world.add(obj.p);cyclists.set(key,obj)
    }
    const obj=cyclists.get(key),gap=r.d-d;
    obj.p.visible=gap>-3.2&&gap<100;
    if(!obj.p.visible)continue;
    anchor(obj.p,gap,(r.x-1.5)*1.44);
    obj.p.position.y+=.027;
    obj.p.rotation.y-=Math.atan2(r.lateral*1.44,Math.max(6,r.v))*.64;
    obj.move(r)
   }
   const lane=(player.follow-1.5)*1.44;
   cam.aspect=aspect;cam.fov=aspect<.9?66:51;
   const back=(aspect<.9?5.7:5.35)+player.attack*.37;
   cam.position.set(-back,2.36+height(-back)*.45,lane*.79+.18);
   cam.lookAt(7,.34+height(7)*.64,lane*.6+side(7)*.65);
   cam.updateProjectionMatrix();
   const panorama=$('#sky');
   panorama.hidden=false;C.style.background='transparent';
   const horizon=.5-(cam.position.y-.34-height(7)*.64)/(back+7)/(2*Math.tan(cam.fov*Math.PI/360));
   const skyHeight=Math.max(innerWidth*.38,innerHeight*.72);
   panorama.style.backgroundSize=skyHeight*3+'px '+skyHeight+'px';
   panorama.style.backgroundPosition=(50+10*sin(heading(d)))+'% '+(innerHeight*horizon-.86*skyHeight)+'px';
   renderer.render(world,cam)
  }
 }
 // Separate rig for the victory cutaway. The two frame sections pivot at
 // the top tube. Keep the hands attached to the moving grips.
 function victoryStage(id,kind){
  const set=new T.Scene(),cam=new T.PerspectiveCamera(40,1,.05,35);
  set.add(new T.HemisphereLight(0xffeee0,0x937396,1.6));
  const key=new T.DirectionalLight(0xffdfbf,2.2);key.position.set(-3,6,4);set.add(key);
  const rig=cyclist(id,kind,true);
  const {p,parts,legs,torso,face,rear,front,shade}=rig;
  set.add(p);
  const halves=[-1,1].map(dir=>{
   const pivot=bundle(p,.12,.825,0);
   for(const part of parts){
    if(part===shade)continue;
    const side=part===front?1:part===rear?-1:part.position.x>.12?1:-1;
    if(side===dir){pivot.add(part);part.position.x-=.12;part.position.y-=.825}
   }
   return pivot
  });
  for(const leg of legs)leg.crank.visible=false;
  box(set,0x393349,0,-.05,0,16,.09,8);
  for(let i=-14;i<15;i++)for(let j=0;j<2;j++)box(set,(i+j)%2?ink:white,i*.25,.002,-.73+j*.25,.25,.012,.25);
  const flakes=Array.from({length:60},(_,i)=>box(set,[gold,ruby,white,cyan][i%4],0,0,0,.084,.039,.015));
  const mix=(a,b,t)=>a.map((v,i)=>v+(b[i]-v)*t);
  const step=(t,a,b)=>{const u=clamp((t-a)/(b-a),0,1);return u*u*(3-2*u)};
  return t=>{
   const off=step(t,.12,1.1),turn=step(t,.42,1.22),lift=step(t,1.25,2.14);
   const slam=step(t,2.43,2.76),crack=step(t,2.76,3.03),cheer=step(t,3.15,3.87);
   const kneeUp=step(t,2.38,2.72)-step(t,3,3.53);
   const hip=[-.185+.26*off,1.034-.108*off+.09*sin(off*Math.PI)-.12*slam+.12*cheer,-.44*off];
   const pitch=.48+.44*off+.54*lift-.65*slam+.76*cheer;
   torso.position.set(...hip);torso.rotation.set(0,-turn*Math.PI/2,pitch,'YXZ');
   face.rotation.z=-pitch-.08-.2*kneeUp;
   torso.updateMatrixWorld(true);
   rear.rotation.z=front.rotation.z=-9*t/(1+2*t)+crack*3;
   shade.scale.x=1-.42*lift;
   const height=.825+1.22*lift-.9*slam+.66*cheer;
   for(let i=0;i<2;i++){
    const dir=i*2-1,half=halves[i];
    half.position.set(.12+dir*(.23*crack+.04*cheer),height+.08*cheer*sin(10*t+dir),.055*lift);
    half.rotation.z=dir*(-.96*crack+1.55*cheer);
    const {shoe,thigh,quad,band,knee,calf,sock,hand,sleeve,arm,wrist}=legs[1-i];
    const swing=Math.sin(Math.PI*off),up=i?kneeUp:0;
    const ankle=mix([-.06,.34-dir*.17,-dir*.115],[.07+.29*dir,.08,-.46],off);
    if(!i){ankle[0]-=.64*swing;ankle[1]+=1.04*swing}
    ankle[0]-=.14*up;ankle[1]+=.58*up;ankle[2]+=.39*up;
    const pelvis=[hip[0]+dir*.103*turn,hip[1],hip[2]-dir*.1*(1-turn)];
    const mid=mix(pelvis,ankle,.5);
    const bend=Math.sqrt(Math.max(.001,.46**2-vec(...pelvis).distanceToSquared(vec(...ankle))*.25));
    mid[0]+=(1-turn)*bend;mid[2]+=bend*turn;
    mid[1]+=.235*up;
    shoe.position.set(...ankle);shoe.rotation.y=-turn*Math.PI/2;
    knee.position.set(...mid);align(thigh,pelvis,mix(pelvis,mid,.7));
    align(quad,mix(pelvis,mid,.7),mid);align(band,mix(pelvis,mid,.64),mix(pelvis,mid,.7));
    align(calf,mid,mix(mid,ankle,.64));align(sock,mix(mid,ankle,.64),ankle);
    const shoulder=torso.localToWorld(vec(.5,0,-dir*.13)).toArray();
    const grip=vec(dir*.258,dir*.018,0).applyQuaternion(half.quaternion).add(half.position);
    const fist=mix([.57,.925,-dir*.19],grip.toArray(),step(t,.38,1.24));
    const elbow=mix(shoulder,fist,.5);
    const flex=Math.sqrt(Math.max(.001,.365**2-vec(...shoulder).distanceToSquared(vec(...fist))*.25));
    elbow[0]+=dir*flex*turn;elbow[1]-=.12*(1-turn);elbow[2]-=.05;
    hand.position.set(...fist);align(sleeve,shoulder,mix(shoulder,elbow,.51));
    align(arm,mix(shoulder,elbow,.51),elbow);align(wrist,elbow,fist)
   }
   const age=t-2.76;
   flakes.forEach((m,i)=>{
    m.visible=age>=0;
    m.position.set(.1+sin(i*18)*age*(.9+i%6*.41),1.14+age*(2+i%8*.52)-3.1*age*age,.12+cos(i)*age);
    m.rotation.set(i+age*8,i,age*6)
   });
   cam.aspect=innerWidth/innerHeight;
   const shake=age>=0?.065*Math.exp(-age*10)*sin(age*88):0;
   cam.position.set(.1+shake,1.46+shake,Math.max(4.6,4.48/cam.aspect));
   cam.lookAt(.1,1.29,0);cam.updateProjectionMatrix();
   C.style.background='radial-gradient(circle at 50% 46%,#ffdc51,#e94818 45%,#48152c 85%)';
   renderer.render(set,cam)
  }
 }
 const ceremonies=new Map();
 function drawCelebration(winner,t){
  const kind=winner===player?bike:0,key=winner.id+'/'+kind;
  if(!ceremonies.has(key))ceremonies.set(key,victoryStage(winner.id,kind));
  ceremonies.get(key)(t)
 }
 let chaseView;
 return function render(winner,t){
  if(winner||!roadMode)$('#sky').hidden=true;
  if(winner){drawCelebration(winner,t);return}
  if(roadMode){chaseView??=makeChase();chaseView();return}
  if(chaseView||ceremonies.size)C.style.background='';
  const aspect=innerWidth/innerHeight,portrait=aspect<.85;
  const h=(portrait?Math.max(9.9,5/aspect):7.7)+player.attack*.5,w=h*aspect;
  const factor=Math.min(.38,w/43),offset=state==='replay'?0:-w*.19,d=player.d;
  const center=portrait?1.16:1.04;
  const elevation=portrait?11:8;
  const skyHeight=51+100*(center*48-9.45*elevation)/Math.hypot(48,elevation)/h;
  const skyWidth=Math.max(innerWidth,innerHeight*skyHeight*.03);
  C.style.backgroundSize=skyWidth+'px '+skyHeight+'%';
  C.style.backgroundPosition=(-d*factor*innerHeight/(h-player.attack*.5)*.075)+'px top';
  asphalt.offset.x=d*factor*.06;
  camera.left=-w/2;camera.right=w/2;camera.top=h/2;camera.bottom=-h/2;
  camera.position.set(0,center+elevation,48);camera.lookAt(0,center,0);camera.updateProjectionMatrix();
  const pos=s=>offset+(s-d)*factor;
  // Expand the last bike length continuously in the compressed side view.
  const near=(distance,reach)=>pos(distance)+clamp((distance-d)/reach,-1,1)*reach*(1-factor);
  for(const {root,spacing,rate,i,period} of layers){
   root.position.x=loop(i*spacing-d*factor*rate,period);
   root.visible=Math.abs(root.position.x)<w/2+3
  }
  wake.visible=player.draft&&player.wheel>=0;
  if(wake.visible){
   const lead=rows[player.wheel],span=Math.max(.08,near(lead.d,bikeLength)-offset-1.79);
   wake.position.set(offset+.91,0,(player.x-1.5)*4.55);
   for(const rail of rails){rail.position.x=span/2;rail.scale.x=span}
   pulse.position.x=span*player.charge
  }
  marks.forEach((a,i)=>a.forEach(m=>m.position.x=loop(i*3-d*factor,81)));
  crowd.forEach(({stand,marker})=>{stand.position.x=pos(marker);stand.visible=Math.abs(stand.position.x)<w/2+6});
  lines.forEach(({p,d})=>p.position.x=pos(d));
  fleet.forEach(v=>v.p.visible=false);
  for(const r of rows){
   const key=[r.id,chosen,r===player?bike:0].join('/');
   if(!fleet.has(key))fleet.set(key,cyclist(r.id,r===player?bike:0));
   const obj=fleet.get(key);
   obj.p.visible=true;
   const separation=clamp((1-Math.abs(r.x-player.x))/(1-bikeWidth),0,1);
   obj.p.position.set(pos(r.d)+separation*(near(r.d,bikeLength)-pos(r.d)),.025,(r.x-1.5)*4.55);
   obj.p.rotation.z=stage(r.d)[2]*.72+(r.fumble?.075*sin(clock*26):0);
   obj.move(r)
  }
  const counts={};pool.forEach(o=>o.p.visible=false);alarm.forEach(a=>a.visible=false);
  for(const o of events){
   const x=near(o.d,hazardReach(o));
   if(state==='replay'||!o.live||(o.seen.has(chosen)&&!warnings[o.type])||x>w/2+3||x< -w/2-2)continue;
   const key=o.type+(counts[o.type]=(counts[o.type]||0)+1);
   if(!pool.has(key))pool.set(key,obstacle(o.type));
   const {p,body,motion}=pool.get(key);p.visible=true;p.position.set(x,.024,(o.lane-1.5)*4.55);
   body.position.y=o.type==='k'?.31*Math.max(0,sin(clock*4)):o.type==='?'||o.type==='+'?.11*sin(clock*6):0;
   body.rotation.y=o.type==='t'?o.lean*.36:o.type==='p'?-o.dir*1.1:0;
   for(const animate of motion)animate(o.age,o);
   if(o.type==='s'||o.type==='k')body.rotation.y=-.42*o.lean;
   if(o.type==='?')body.rotation.y=.25*sin(clock*3);
   if(warnings[o.type]&&!o.seen.has(chosen)&&o.d>player.d&&approach(o,player)<warningLead){
    alarm.forEach((a,i)=>{if(Math.abs(predictedLane(o,player)-i)<hitWidth(o)+.06){
     a.visible=true;a.position.x=offset+1.65;a.scale.x=1.2+.21*sin(clock*13)
    }})
   }
  }
  particles.forEach((m,i)=>{const b=bursts[i];m.visible=!!b;if(b)m.position.set(offset+cos(b.a)*b.t*2,1+sin(b.a)*b.t*2,(player.x-1.5)*4.55+.42)});
  renderer.render(scene,camera)
 }
}

