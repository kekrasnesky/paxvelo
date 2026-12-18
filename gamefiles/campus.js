"use strict";
// World axes: course along X, elevation Y, four parallel tracks along Z.
function makeStage(renderer){
 const T=THREE,scene=new T.Scene();
 const ink=0x14132c,white=0xffffff,gold=0xffce22,ruby=0xeb2043,steel=0x8798be,cyan=0x28f8ff;
 const vec=(...a)=>new T.Vector3(...a),Y=vec(0,1,0);
 const colors=new Map(),shapes=new Map();
 // Surface detail in object space, so it stays put as scenery is re-anchored
 // each frame: colour variation plus a fine bump. Styles: 0 worn paint,
 // 1 wood grain, 2 board siding, 3 crop rows, -1 none. It fades with distance.
 const detailCommon=`varying vec3 vDetail;
float dh(vec3 p){return fract(sin(dot(p,vec3(127.1,311.7,74.7)))*43758.5453);}
float dn(vec3 p){vec3 i=floor(p),f=fract(p);f=f*f*(3.-2.*f);
 return mix(mix(mix(dh(i),dh(i+vec3(1,0,0)),f.x),mix(dh(i+vec3(0,1,0)),dh(i+vec3(1,1,0)),f.x),f.y),
  mix(mix(dh(i+vec3(0,0,1)),dh(i+vec3(1,0,1)),f.x),mix(dh(i+vec3(0,1,1)),dh(i+vec3(1,1,1)),f.x),f.y),f.z);}
float fbm(vec3 p){return .5*dn(p)+.25*dn(p*2.03)+.125*dn(p*4.1)+.0625*dn(p*8.3);}
float detailHeight(vec3 p){
#if DETAIL_STYLE==1
 return .6*fbm(p*vec3(2.,16.,16.))+.4*fbm(p*vec3(16.,2.,16.));
#elif DETAIL_STYLE==2
 float f=fract(p.y/.24);
 return .5+.22*dh(vec3(floor(p.y/.24),0.,0.))+.25*fbm(p*vec3(2.,24.,2.))-.45*(1.-smoothstep(0.,.1,f));
#elif DETAIL_STYLE==3
 return .45+.25*sin(p.z*22.+3.*fbm(p*1.5))+.35*fbm(p*vec3(26.,3.,26.));
#else
 return .7*fbm(p*3.)+.3*dn(p*40.);
#endif
}`;
 function rim(m,style=0,amount=1,glow=true){
  m.customProgramCacheKey=()=>'detail'+style+amount+glow;
  m.onBeforeCompile=s=>{
   if(style>=0){
    s.vertexShader=s.vertexShader.replace('#include <common>','#include <common>\nvarying vec3 vDetail;')
     .replace('#include <begin_vertex>',`#include <begin_vertex>
#ifdef USE_INSTANCING
 mat4 detailM=modelMatrix*instanceMatrix;
#else
 mat4 detailM=modelMatrix;
#endif
 vDetail=position*vec3(length(detailM[0].xyz),length(detailM[1].xyz),length(detailM[2].xyz));`);
    s.fragmentShader=s.fragmentShader.replace('#include <common>','#include <common>\n#define DETAIL_STYLE '+style+'\n'+detailCommon)
     .replace('#include <color_fragment>',`#include <color_fragment>
 float detailFade=${amount.toFixed(2)}*clamp(1.-length(vViewPosition)/45.,0.,1.);
 float detailH=detailHeight(vDetail);
 diffuseColor.rgb*=mix(1.,mix(.66,1.12,detailH),detailFade);`)
     .replace('#include <normal_fragment_maps>',`#include <normal_fragment_maps>
 {vec3 dpx=dFdx(-vViewPosition),dpy=dFdy(-vViewPosition);
  vec3 r1=cross(dpy,normal),r2=cross(normal,dpx);float det=dot(dpx,r1);
  vec3 grad=sign(det)*(dFdx(detailH)*r1+dFdy(detailH)*r2)*.06*detailFade;
  normal=normalize(abs(det)*normal-grad);}`)
   }
   if(glow)s.fragmentShader=s.fragmentShader.replace('#include <emissivemap_fragment>','#include <emissivemap_fragment>\n float rimLight=pow(1.-clamp(dot(normal,normalize(vViewPosition)),0.,1.),3.);\n totalEmissiveRadiance+=vec3(1.,.62,.36)*rimLight*.36;')
  };
  return m
 }
 function material(c,flat=false){
  const id=c+'-'+flat;
  if(!colors.has(id))colors.set(id,flat?new T.MeshBasicMaterial({color:c}):rim(new T.MeshStandardMaterial({color:c,roughness:c===steel?.25:c===ink?.58:.73,metalness:c===steel?.58:.04}),c===steel?-1:c===0x67432a||c===0x9e7347?1:0,c===0x67432a||c===0x9e7347?1.3:.55));
  return colors.get(id)
 }
 const light=new T.DirectionalLight(0xffedd8,2.15);light.position.set(-4,8,4);scene.add(light,new T.HemisphereLight(0xfff5ff,0xb080eb,1.65));
 function add(parent,obj,x=0,y=0,z=0){parent.add(obj);obj.position.set(x,y,z);return obj}
 function bundle(p,...a){return add(p,new T.Group(),...a)}
 const ball=new T.SphereGeometry(1,20,14),cube=new T.BoxGeometry(),tube=new T.CylinderGeometry(1,1,1,10);
 function solid(p,geo,c,x,y,z,w,h,d,edge=false,flat=false){
  const m=add(p,new T.Mesh(geo,material(c,flat)),x,y,z);m.scale.set(w,h,d);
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
 // A wheel: the game's spinning spokes and hub around the Meshy tyre and rim.
 function wheel(p,x,r,tyre){
  const m=bundle(p,x,r,0),spokes=[];
  for(let i=0;i<20;i++){const a=i*Math.PI/10;spokes.push(0,0,i%2?.024:-.024,.262*cos(a+(i%2)*.08),.262*sin(a+(i%2)*.08),0)}
  const geo=new T.BufferGeometry();geo.setAttribute('position',new T.Float32BufferAttribute(spokes,3));
  add(m,new T.LineSegments(geo,new T.LineBasicMaterial({color:0x1d1e26})));
  bar(m,0x2a2b31,[0,0,-.05],[0,0,.05],.022);
  for(const k of [-1,1])bar(m,0x2a2b31,[0,0,k*.022],[0,0,k*.028],.034);
  m.add(tyre);
  return m
 }
 // Meshy bike: decode the baked parts once, then give each rider a material
 // whose blue paint is recoloured to their own frame colour (Karl keeps the blue).
 const bikeTex=(id,srgb)=>{
  const image=document.querySelector(id),tex=new T.Texture(image);
  tex.flipY=false;tex.anisotropy=4;if(srgb)tex.colorSpace=T.SRGBColorSpace;
  if(image.complete)tex.needsUpdate=true;else image.addEventListener('load',()=>tex.needsUpdate=true);
  return tex
 };
 let bikeShapes,bikeMaps;
 function bikeShape(data){
  const bin=Uint8Array.from(atob(data),c=>c.charCodeAt(0)),head=new DataView(bin.buffer);
  const n=head.getUint32(0,true),t=head.getUint32(4,true);let at=8;
  const take=(Type,count)=>{const bytes=count*Type.BYTES_PER_ELEMENT,a=new Type(bin.buffer.slice(at,at+bytes));at+=bytes;return a};
  const pos=take(Int16Array,n*3),nor=take(Int8Array,n*3),uv=take(Uint16Array,n*2),tri=take(Uint16Array,t*3);
  const g=new T.BufferGeometry();
  g.setAttribute('position',new T.Float32BufferAttribute(Float32Array.from(pos,v=>v/16000),3));
  g.setAttribute('normal',new T.Float32BufferAttribute(Float32Array.from(nor,v=>v/127),3));
  g.setAttribute('uv',new T.Float32BufferAttribute(Float32Array.from(uv,v=>v/65535),2));
  g.setIndex(new T.BufferAttribute(tri,1));g.computeBoundingSphere();
  return g
 }
 function bikeParts(id){
  bikeShapes??=Object.fromEntries(Object.entries(bikeMesh).map(([k,v])=>[k,bikeShape(v.data)]));
  bikeMaps??={map:bikeTex('#bikeColor',true),normalMap:bikeTex('#bikeNormal'),mr:bikeTex('#bikeMR')};
  const paint=new T.Color([0xf93338,0x00bb99,0xff9723,0x118bff][id]);
  const m=new T.MeshStandardMaterial({map:bikeMaps.map,normalMap:bikeMaps.normalMap,roughnessMap:bikeMaps.mr,metalnessMap:bikeMaps.mr,roughness:1,metalness:1});
  m.customProgramCacheKey=()=>'bike'+(id===3);
  m.onBeforeCompile=s=>{
   s.uniforms.paint={value:paint};
   s.fragmentShader=s.fragmentShader.replace('#include <common>','#include <common>\nuniform vec3 paint;')
    .replace('#include <map_fragment>',`#include <map_fragment>
 ${id===3?'':`{vec3 c=diffuseColor.rgb;float hi=max(c.r,max(c.g,c.b)),lo=min(c.r,min(c.g,c.b));
  float blue=smoothstep(.25,.5,(hi-lo)/(hi+1e-4))*smoothstep(.0,.06,c.b-max(c.r,c.g));
  float lum=dot(c,vec3(.2126,.7152,.0722));
  diffuseColor.rgb=mix(c,paint*lum/max(dot(paint,vec3(.2126,.7152,.0722)),.04),blue);}`}`)
    .replace('#include <emissivemap_fragment>','#include <emissivemap_fragment>\n float rimLight=pow(1.-clamp(dot(normal,normalize(vViewPosition)),0.,1.),3.);\n totalEmissiveRadiance+=vec3(1.,.62,.36)*rimLight*.3;')
  };
  const parts={};
  for(const [k,v] of Object.entries(bikeMesh)){
   const mesh=new T.Mesh(bikeShapes[k],m);
   if(k.startsWith('frame'))mesh.position.set(...v.origin);
   parts[k]=mesh
  }
  return parts
 }
 function cyclist(id,kind,breakable=false){
  const p=bundle(scene);
  // The bike is the Meshy model (art/bike.py): two frame halves and two tyre-and-rim
  // meshes that spin on the game's own spokes and hubs.
  const R=.344,F=.56,frameParts=bikeParts(id);
  const rear=wheel(p,bikeMesh.rear.origin[0],R,frameParts.rear),front=wheel(p,bikeMesh.front.origin[0],R,frameParts.front);
  const shade=shadow(p,1.16,.24);shade.position.x=-.19;
  shade.material=new T.MeshBasicMaterial({color:0x170f1d,transparent:true,opacity:.56,depthWrite:false});
  // On the road the sun casts the real shadow; the painted one is only for the victory stage.
  shade.visible=breakable;
  for(const half of [frameParts.frameRear,frameParts.frameFront])p.add(half);
  const parts=breakable?p.children.slice():null;
  const body=riderBody(id);p.add(body.mesh);
  const torso=body.torso,face=body.head;
  const cranks=[-1,1].map(()=>bar(p,ink,[0,0,0],[0,.1,0],.014));
  const shield=ring(p,cyan,.07,.83,0,1.08,.018);
  const tag=decal(p,id===chosen?'▼':rows[id].name.toUpperCase(),0,1.99,0,id===chosen?.52:.77,.24,id===chosen?'#ffda37':'#fff',id===chosen?'':'#17172b',true);
  // Highlight whoever is sitting on your wheel.
  const sitterTag=ring(p,0xffcf3a,.07,.03,0,.82,.035);sitterTag.rotation.x=Math.PI/2;sitterTag.scale.y=.42;sitterTag.visible=false;
  // Rider size from the club table, relative to Karl.
  p.scale.setScalar(roster[id].height);
  if(breakable){tag.visible=shield.visible=false;for(const c of cranks)c.visible=false;return {p,parts,body,torso,face,rear,front,shade}}
  return {p,move(r){
   const fatigue=clamp(1-r.energy/35,0,1);
   const drive=r.attack, sway=drive*cos(r.phase), forward=.103*drive-.09*r.throwBike;
   tag.position.y=1.93-.12*drive;
   sitterTag.visible=r!==player&&r.draft&&r.wheel===player.id&&r.shelter>.1&&!r.done;
   shade.scale.x=1.15+.14*drive;
   const lift=r.v>.2?1:0;
   const tuck=.49-.27*drive-.18*r.tuck-.09*fatigue+.017*sin(clock*4+id)*lift+.35*r.salute;
   p.rotation.x=.093*sway+r.lean;
   torso.rotation.set(-.11*sway,0,tuck);
   torso.position.set(-.185+forward,1.034+.094*drive-.035*r.throwBike+(.009+.01*drive)*sin(2*r.phase),-.11*sway);
   body.place(-tuck-.11+.06*drive);
   rear.rotation.z=front.rotation.z=-r.d/R;
   shield.visible=false;tag.visible=r!==player&&r.d>=player.d-1&&r.d-player.d<20;
   for(const k of [-1,1]){
    const x=.17*k*cos(r.phase),y=.28-.17*k*sin(r.phase),z=k*.115;
    const hip=[torso.position.x,torso.position.y,z+torso.position.z],ankle=[x-.067,y+.064,z];
    body.leg(k,hip,ankle,[x-.014,y+.035,z],-.11-.18*k*cos(r.phase)-.12*drive);
    align(cranks[(k+1)/2],[0,.28,z*1.2],[x,y,z*1.2]);
    const grip=drive,shoulder=body.shoulder(k);
    const elbow=[.38+forward*.56,1.06-.07*r.tuck+.035*k*sway,k*.2];
    const fist=[F+.028-.02*grip-.48*r.salute,.925-.13*grip+1.1*r.salute,k*(.195+.18*r.salute)];
    body.arm(k,shoulder,elbow,fist)
   }
  }}
 }
 // The sculpted rider (art/rider.py bakes it into rider.js), skinned to twelve bones.
 // Its kit is painted in the shader from the rest-pose surface, after art/kit-reference.jpg.
 const riderShape=(()=>{
  const bin=Uint8Array.from(atob(riderMesh),c=>c.charCodeAt(0)),head=new DataView(bin.buffer);
  const n=head.getUint32(0,true),t=head.getUint32(4,true);let at=8;
  const take=(Type,count)=>{const bytes=count*Type.BYTES_PER_ELEMENT,a=new Type(bin.buffer.slice(at,at+bytes));at+=bytes;return a};
  const pos=take(Int16Array,n*3),nor=take(Int8Array,n*3),bone=take(Uint8Array,n*4),weight=take(Uint8Array,n*4),region=take(Uint8Array,n),tri=take(Uint16Array,t*3);
  return {n,region,attrs:{
   position:new T.Float32BufferAttribute(Float32Array.from(pos,v=>v/16000),3),
   normal:new T.Float32BufferAttribute(Float32Array.from(nor,v=>v/127),3),
   skinIndex:new T.Uint16BufferAttribute(Uint16Array.from(bone),4),
   skinWeight:new T.Float32BufferAttribute(Float32Array.from(weight,v=>v/255),4)},
   index:new T.BufferAttribute(tri,1)}
 })();
 // Region order matches REGIONS in art/rider.py: colour, roughness, metalness.
 function regionLook(id){
  const skin=[0xe9a170,0xcf7f50,0xfbb78a,0xe79a65][id],hair=[0x3b2419,0x18110e,0x7a5a3c,0x4a2c1a][id];
  const lens=[0xe8432b,0x1a8fd8,0xf1b52a,0x6b4be0][id],shoe=[0xf2f2f2,0x17181d,0xf2f2f2,0x17181d][id];
  return [[skin,.55,0],[0xf4f4f2,.72,0],[0xf4f4f2,.72,0],[0x17181f,.48,.05],
   [[0xe32138,0x21ceee,0xffbb16,0x6246f2][id],.3,.15],[0x111218,.6,0],[hair,.85,0],[id===0||id===2?0x4b2f22:skin,id===0||id===2?.9:.55,0],
   [0x14151a,.3,.3],[lens,.08,.75],[0x15161b,.65,0],[0xf6f6f4,.85,0],[shoe,.32,.05],[0x1b1b20,.8,0],[0x0e0f12,.6,0],[skin,.55,0]]
 }
 const kitMap=(()=>{
  const el=document.createElement('canvas');el.width=el.height=1024;
  const map=new T.CanvasTexture(el);map.colorSpace=T.SRGBColorSpace;map.anisotropy=4;
  if(typeof Path2D==='undefined')return map;
  const ctx=el.getContext('2d');
  // The PV logo from logo-light.svg, with the light shapes in black for a white jersey.
  const pts=s=>'M'+s.trim().split(/\s+/).join(' ')+'Z';
  const logo=[['#111',pts('847.67 315.21 647.88 315.21 614.26 367.51 814.33 367.51')],['#d8202c',pts('635.51 165.99 523.06 343.58 494.57 243.3 417.69 243.3 493.19 509.06 493.25 509.07 678.59 218.29 908.26 218.29 941.5 166.14 941.54 165.99')],
   ['#111',pts('238.63 315.21 38.83 315.21 5.21 367.51 205.29 367.51')],['#f7b81c',pts('283.41 240.6 84.24 240.6 50.74 292.9 250.07 292.9')],['#d8202c',pts('327 166.07 325.79 165.99 132.69 165.99 99.35 218.29 294 218.07')],
   ['#111','M486.12,2.07h-135.11s-.02,0-.02.01l-86.76,135.31s0,.04.02.04h76.48s.02,0,.02-.01l36.24-56.85s.01-.01.02-.01h108.9c15.47,0,28.53,13.07,28.53,28.53s-13.07,28.53-28.53,28.53h-102.4s-.02,0-.02.01l-141.84,229.83s0,.04.02.04h76.81s.02,0,.02-.01l91.32-149.86s.01-.01.02-.01h76.07c58.02,0,105.8-46.15,108.42-103.56,2.79-61.2-46.98-111.99-108.23-111.99Z'],
   ['#f7b81c',pts('893.12 240.3 693.95 240.3 660.44 292.61 859.78 292.61')]];
  ctx.save();ctx.translate(190,18);ctx.scale(.68,.68);
  for(const [fill,d] of logo){ctx.fillStyle=fill;ctx.fill(new Path2D(d))}
  ctx.restore();
  ctx.textAlign='center';ctx.font='italic 900 118px Arial';ctx.fillStyle='#111';ctx.fillText('PAXVELO',500,480,640);
  ctx.font='italic 900 170px Arial';ctx.fillStyle='#fff';ctx.fillText('PAXVELO',512,680,980);
  const flag=document.querySelector('.location img');
  const paint=()=>{ctx.drawImage(flag,0,704,300,200);map.needsUpdate=true};
  if(flag?.complete&&flag.naturalWidth)paint();else flag?.addEventListener('load',paint);
  return map
 })();
 // Rest-pose joints for the hem planes, the same pose riderBody binds in. The left leg
 // (negative z) has its pedal back, so it gets its own knee and ankle.
 const restJoints=(()=>{
  const g=v=>'vec3('+v.map(x=>x.toFixed(4)).join(',')+')',hip=[-.185,1.034];
  const leg=k=>{
   const ankle=[.17*k-.067,.344],dx=ankle[0]-hip[0],dy=ankle[1]-hip[1],len=Math.hypot(dx,dy),bend=Math.sqrt(.473**2-len*len/4)/len;
   return [[hip[0]+dx/2-dy*bend,hip[1]+dy/2+dx*bend,.115],[...ankle,.115]]
  };
  const [knee,ankle]=leg(1),[kneeL,ankleL]=leg(-1);
  return ['HIP',[...hip,.115],'KNEE',knee,'ANKLE',ankle,'KNEEL',[kneeL[0],kneeL[1],.115],'ANKLEL',[ankleL[0],ankleL[1],.115],
   'SHOULDER',[hip[0]+.527*cos(.49),hip[1]+.527*sin(.49),.165],'ELBOW',[.38,1.06,.2],'FIST',[.588,.925,.195]]
   .reduce((s,v,i,a)=>i%2?s+'const vec3 '+a[i-1]+'='+g(v)+';\n':s,'')
 })();
 const riderSkin=new T.MeshStandardMaterial({vertexColors:true});
 riderSkin.onBeforeCompile=s=>{
  s.uniforms.kitMap={value:kitMap};
  s.vertexShader=s.vertexShader.replace('#include <common>','#include <common>\nattribute vec3 kit;attribute vec2 finish;varying vec3 vKit;varying vec2 vFinish;varying vec3 vRest;varying vec3 vRestN;')
   .replace('#include <begin_vertex>','#include <begin_vertex>\nvKit=kit;vFinish=finish;vRest=position;vRestN=normal;');
  s.fragmentShader=s.fragmentShader.replace('#include <common>',`#include <common>
varying vec3 vKit;varying vec2 vFinish;varying vec3 vRest;varying vec3 vRestN;uniform sampler2D kitMap;
${restJoints}
float kh(vec3 p){return fract(sin(dot(p,vec3(127.1,311.7,74.7)))*43758.5453);}
float cell(vec3 p){vec3 i=floor(p),f=fract(p);float best=9.,id=0.;
 for(int x=-1;x<=1;x++)for(int y=-1;y<=1;y++)for(int z=-1;z<=1;z++){vec3 g=vec3(x,y,z),o=g+vec3(kh(i+g),kh(i+g+17.),kh(i+g+31.))-f;float e=dot(o,o);if(e<best){best=e;id=kh(i+g+5.);}}
 return id;}
vec3 kitPaint(vec3 p,vec3 n,float sleeve){
 vec2 q=p.xy-vec2(-.185,1.034);
 float u=.8823*q.x+.4706*q.y,v=-.4706*q.x+.8823*q.y,w=p.z,nv=-.4706*n.x+.8823*n.y;
 float big=cell(p*vec3(4.,4.,5.)),fine=cell(p*15.);
 float g=big<.5?.9:big<.75?.66:big<.9?.56:.48;
 vec3 col=vec3(g-.05*fine*step(g,.8)-.02*fine);
 if(sleeve>.5){vec3 d=fract(p*58.)-.5;col*=1.-.3*smoothstep(.3,.24,length(d));}
 float side=smoothstep(.86,.9,abs(n.z))*smoothstep(.03,.06,u)*smoothstep(.42,.38,u)*(1.-sleeve);
 if(side>0.){vec2 t=vec2((u-.07)/.32,(v+.03)/.06);if(w<0.)t.x=1.-t.x;
  float ink=all(greaterThan(t,vec2(0)))&&all(lessThan(t,vec2(1)))?texture2D(kitMap,vec2(t.x,.3125+t.y*.1875)).a:0.;
  col=mix(col,mix(vec3(.006),vec3(.85),ink),side);}
 if(nv>.15&&sleeve<.5){vec2 t=vec2((w+.2)/.4,(u-.2)/.2);
  if(all(greaterThan(t,vec2(0)))&&all(lessThan(t,vec2(1)))){vec4 logo=texture2D(kitMap,vec2(t.x,.5+t.y*.5));col=mix(col,logo.rgb,logo.a*smoothstep(.15,.3,nv));}}
 if(sleeve>.5&&n.z*sign(w)>.35){vec2 o=p.xy-vec2(.322,1.19);vec2 t=vec2(dot(o,vec2(.91,.41))/.072+.5,-dot(o,vec2(.41,-.91))/.048+.5);if(w<0.)t.x=1.-t.x;
  if(all(greaterThan(t,vec2(0)))&&all(lessThan(t,vec2(1))))col=texture2D(kitMap,vec2(t.x*.293,.1172+t.y*.1953)).rgb;}
 col=mix(col,vec3(.006),(1.-smoothstep(.078,.088,length(vec2(v-.03,w))))*smoothstep(.49,.51,u)*(1.-sleeve));
 return col;
}
vec2 seg(vec3 p,vec3 a,vec3 b){vec3 ab=b-a;float t=clamp(dot(p-a,ab)/dot(ab,ab),0.,1.);return vec2(t,length(p-a-ab*t));}
// Shorts, sleeve, cuff and sock hems are planes across the rest-pose limbs.
vec3 limbPaint(vec3 p,vec3 n,vec3 skin){
 float k=p.z>0.?1.:-1.;vec3 m=vec3(1,1,k);
 vec2 th=seg(p,HIP*m,KNEE*m),sh=seg(p,KNEE*m,ANKLE*m),ua=seg(p,SHOULDER*m,ELBOW*m),fa=seg(p,ELBOW*m,FIST*m);
 if(k<0.){th=seg(p,HIP*m,KNEEL*m);sh=seg(p,KNEEL*m,ANKLEL*m);}
 float best=min(min(th.y,sh.y),min(ua.y,fa.y));
 if(best==fa.y)return skin;
 if(best==ua.y)return ua.x<.43?kitPaint(p,n,1.):ua.x<.5?vec3(.006):skin;
 if(best==th.y)return th.x<.84?vec3(.009):skin;
 return sh.x>.68?vec3(.88):skin;
}`).replace('#include <color_fragment>','#include <color_fragment>\nif(vKit.x>.01)diffuseColor.rgb=mix(diffuseColor.rgb,kitPaint(vRest,normalize(vRestN),vKit.y),vKit.x);\nif(vKit.z>.01)diffuseColor.rgb=mix(diffuseColor.rgb,limbPaint(vRest,normalize(vRestN),diffuseColor.rgb),vKit.z);')
   .replace('#include <roughnessmap_fragment>','float roughnessFactor=vFinish.x;')
   .replace('#include <metalnessmap_fragment>','float metalnessFactor=vFinish.y;')
   .replace('#include <emissivemap_fragment>','#include <emissivemap_fragment>\n float rimLight=pow(1.-clamp(dot(normal,normalize(vViewPosition)),0.,1.),3.);\n totalEmissiveRadiance+=vec3(1.,.62,.36)*rimLight*.3;')
 };
 function riderBody(id){
  const {n,region,attrs,index}=riderShape,look=regionLook(id).map(([c,r,m])=>[new T.Color(c),r,m]);
  const color=new Float32Array(n*3),finish=new Float32Array(n*2),kit=new Float32Array(n*3);
  for(let i=0;i<n;i++){
   const [c,r,m]=look[region[i]];color.set([c.r,c.g,c.b],i*3);finish.set([r,m],i*2);
   kit.set([region[i]===1||region[i]===2?1:0,region[i]===2?1:0,region[i]===15||region[i]===3?1:0],i*3)
  }
  const geo=new T.BufferGeometry();
  for(const [k,a] of Object.entries(attrs))geo.setAttribute(k,a);
  geo.setIndex(index);
  geo.setAttribute('color',new T.Float32BufferAttribute(color,3));
  geo.setAttribute('finish',new T.Float32BufferAttribute(finish,2));
  geo.setAttribute('kit',new T.Float32BufferAttribute(kit,3));
  const mesh=new T.SkinnedMesh(geo,riderSkin);mesh.frustumCulled=false;
  // Bone order matches BONES in art/rider.py.
  const bones=Array.from({length:12},()=>new T.Bone()),[torso,head]=bones;
  for(const b of bones)mesh.add(b);
  const limbs={thigh:[2,3],shin:[4,5],foot:[6,7],arm:[8,9],fore:[10,11]},rest=new Map(),tmp=vec(),q=new T.Quaternion(),Z=vec(0,0,1);
  let size=[1,.96,.98,1.03][id],build=1;
  function seg(b,a,c){
   tmp.set(c[0]-a[0],c[1]-a[1],c[2]-a[2]);const len=tmp.length();
   if(!rest.has(b))rest.set(b,len);
   b.position.set(...a);b.quaternion.setFromUnitVectors(Y,tmp.divideScalar(len));b.scale.set(build,len/rest.get(b),build)
  }
  const side=k=>(k+1)/2;
  const api={mesh,torso,head,
   place(tilt){torso.scale.set(1,build,build);torso.updateMatrix();head.position.set(.72,.094,0).applyMatrix4(torso.matrix);head.quaternion.copy(torso.quaternion).multiply(q.setFromAxisAngle(Z,tilt));head.scale.setScalar(size)},
   shoulder(k){return vec(.527,0,k*.165).applyMatrix4(torso.matrix).toArray()},
   leg(k,hip,ankle,foot,toe,turn=0,raise=0){
    const dx=ankle[0]-hip[0],dy=ankle[1]-hip[1],dz=ankle[2]-hip[2],len=Math.hypot(dx,dy,dz);
    const bend=Math.sqrt(Math.max(1e-4,.473**2-len*len/4))/len,flat=Math.hypot(dx,dy)||1;
    const knee=[hip[0]+dx/2-dy/flat*len*bend*(1-turn),hip[1]+dy/2+dx/flat*len*bend*(1-turn)+raise,hip[2]+dz/2+len*bend*turn];
    seg(bones[limbs.thigh[side(k)]],hip,knee);seg(bones[limbs.shin[side(k)]],knee,ankle);
    const f=bones[limbs.foot[side(k)]];f.position.set(...foot);f.rotation.set(0,-turn*Math.PI/2,toe,'YXZ');
    return knee
   },
   arm(k,shoulder,elbow,fist){seg(bones[limbs.arm[side(k)]],shoulder,elbow);seg(bones[limbs.fore[side(k)]],elbow,fist)}
  };
  // Bind in the pose art/rider.py sculpted: pedals level, a 0.49 rad tuck, hands on the hoods.
  torso.position.set(-.185,1.034,0);torso.rotation.set(0,0,.49);api.place(-.6);head.scale.setScalar(1);
  for(const k of [-1,1]){
   const x=.17*k,z=k*.115;
   api.leg(k,[-.185,1.034,z],[x-.067,.344,z],[x-.014,.315,z],-.11-.18*k);
   api.arm(k,api.shoulder(k),[.38,1.06,k*.2],[.588,.925,k*.195])
  }
  mesh.updateMatrixWorld(true);mesh.bind(new T.Skeleton(bones));
  build=roster[id].build;
  return api
 }

 let seed=41;
 function rand(){seed=seed*16807%2147483647;return seed/2147483647}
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
 // The chase view uses metres in all three axes. Rebase around the rider
 // each frame, sampling the course bearing and elevation ahead.
 // Desktop gets MSAA, a bigger shadow map and bloom. Phones keep the grade only.
 const fine=typeof matchMedia==='function'&&matchMedia('(pointer:fine)').matches;
 // Post-processing: render to a half-float target, bloom the bright parts,
 // then grade towards a sunset and tone-map with ACES on the way to the screen.
 function makePost(){
  const opts={type:T.HalfFloatType,depthBuffer:false};
  const scene=new T.WebGLRenderTarget(1,1,{type:T.HalfFloatType,samples:fine?4:0});
  const glow=[0,1,2,3].map(()=>new T.WebGLRenderTarget(1,1,opts));
  const screen=new T.OrthographicCamera(-1,1,1,-1,0,1),stage=new T.Scene(),quad=new T.Mesh(new T.PlaneGeometry(2,2));
  stage.add(quad);
  const vertexShader='varying vec2 vUv;void main(){vUv=uv;gl_Position=vec4(position.xy,0.,1.);}';
  const pass=(fragmentShader,uniforms)=>new T.ShaderMaterial({vertexShader,fragmentShader,uniforms,depthTest:false,depthWrite:false,toneMapped:false});
  const bright=pass('uniform sampler2D map;varying vec2 vUv;void main(){vec4 c=texture2D(map,vUv);float l=dot(c.rgb,vec3(.2126,.7152,.0722));gl_FragColor=vec4(c.rgb*smoothstep(1.05,1.9,l),1.);}',{map:{value:null}});
  const blur=pass('uniform sampler2D map;uniform vec2 dir;varying vec2 vUv;void main(){vec3 c=texture2D(map,vUv).rgb*.227;c+=(texture2D(map,vUv+dir*1.385).rgb+texture2D(map,vUv-dir*1.385).rgb)*.316;c+=(texture2D(map,vUv+dir*3.231).rgb+texture2D(map,vUv-dir*3.231).rgb)*.07;gl_FragColor=vec4(c,1.);}',{map:{value:null},dir:{value:new T.Vector2()}});
  const final=new T.ShaderMaterial({vertexShader,depthTest:false,depthWrite:false,transparent:true,
   uniforms:{map:{value:scene.texture},glowA:{value:glow[0].texture},glowB:{value:glow[2].texture},strength:{value:fine?.42:0}},
   fragmentShader:`uniform sampler2D map,glowA,glowB;uniform float strength;varying vec2 vUv;
    void main(){
     vec4 c=texture2D(map,vUv);
     vec3 g=(texture2D(glowA,vUv).rgb+texture2D(glowB,vUv).rgb)*strength;
     vec3 col=c.rgb;
     float l=dot(col,vec3(.2126,.7152,.0722));
     col=mix(col*vec3(.93,.94,1.05),col*vec3(1.07,1.,.88),smoothstep(.04,.7,l));
     col=mix(vec3(l),col,1.08)+g;
     gl_FragColor=vec4(col,max(c.a,clamp(dot(g,vec3(.4)),0.,1.)));
     #include <tonemapping_fragment>
     #include <colorspace_fragment>
    }`});
  const size=new T.Vector2();
  function draw(material,target){quad.material=material;renderer.setRenderTarget(target);renderer.render(stage,screen)}
  return (world,cam)=>{
   renderer.getDrawingBufferSize(size);
   if(scene.width!==size.x||scene.height!==size.y){
    scene.setSize(size.x,size.y);
    glow.forEach((t,i)=>t.setSize(Math.max(1,size.x>>(i<2?1:2)),Math.max(1,size.y>>(i<2?1:2))))
   }
   renderer.setRenderTarget(scene);renderer.setClearColor(0,0);renderer.clear();renderer.render(world,cam);
   if(fine){
    bright.uniforms.map.value=scene.texture;draw(bright,glow[0]);
    for(const [a,b] of [[0,1],[2,3]]){
     if(a===2){blur.uniforms.map.value=glow[0].texture;blur.uniforms.dir.value.set(1/glow[2].width,0);draw(blur,glow[2])}
     blur.uniforms.map.value=glow[a].texture;blur.uniforms.dir.value.set(1/glow[a].width,0);draw(blur,glow[b]);
     blur.uniforms.map.value=glow[b].texture;blur.uniforms.dir.value.set(0,1/glow[a].height);draw(blur,glow[a])
    }
   }
   draw(final,null)
  }
 }
 // Dust, sparks and confetti live in course coordinates: distance, lane and height.
 const sparks=[],sparkMax=260;
 const sparkGeo=new T.BufferGeometry();
 sparkGeo.setAttribute('position',new T.Float32BufferAttribute(new Float32Array(sparkMax*3),3));
 sparkGeo.setAttribute('color',new T.Float32BufferAttribute(new Float32Array(sparkMax*3),3));
 const sparkPoints=new T.Points(sparkGeo,new T.PointsMaterial({size:.075,vertexColors:true,transparent:true,depthWrite:false,sizeAttenuation:true}));
 sparkPoints.frustumCulled=false;
 const tint=new T.Color();
 function emit(n,d,x,h,spread,lift,colors,life=.9){
  for(let i=0;i<n&&sparks.length<sparkMax;i++){
   tint.set(colors[i%colors.length]);
   sparks.push({d,x,h,vd:(Math.random()-.5)*spread,vx:(Math.random()-.5)*spread,vh:lift*(.4+Math.random()),t:0,life:life*(.6+Math.random()*.6),r:tint.r,g:tint.g,b:tint.b})
  }
 }
 let lastFx=0;
 function stepSparks(dt){
  for(const e of effects.splice(0)){
   const r=rows[e.id];if(!r)continue;
   if(e.type==='contact')emit(18,r.d+.6,r.x,.35,2.4,1.6,['#ffd56a','#ff8a3a','#fff3c4'],.5);
   if(e.type==='prime')emit(70,r.d+1,r.x,1.6,5,2.6,['#ffda37','#e2203a','#ffffff','#5bf8bf'],1.6);
   if(e.type==='finish')emit(120,finish+1,1.5,2.2,9,3.2,['#ffda37','#e2203a','#ffffff','#5bf8bf','#d5acff'],2.2)
  }
  // Road dust kicks up behind anyone sprinting near the camera.
  for(const r of rows)if(r.sprinting&&!r.done&&Math.abs(r.d-player.d)<25&&r.v>6&&Math.random()<dt*28)
   emit(1,r.d-.5,r.x+(Math.random()-.5)*.12,.05,.8,.35,['#c9b79a','#e3d4b8'],.7);
  for(const p of sparks){p.t+=dt;p.d+=p.vd*dt;p.x+=p.vx*dt/1.44;p.h+=p.vh*dt;p.vh-=3.2*dt}
  for(let i=sparks.length-1;i>=0;i--)if(sparks[i].t>sparks[i].life||sparks[i].h<-.1)sparks.splice(i,1)
 }
 function makeChase(){
  const world=new T.Scene(),cam=new T.PerspectiveCamera(56,1,.075,145),post=makePost();
  world.add(sparkPoints);
  world.fog=new T.Fog(0xe4d6c1,26,105);
  const sunlight=new T.DirectionalLight(0xffe2b4,1.48);
  sunlight.position.set(17,14,-13);sunlight.target.position.x=9;
  sunlight.castShadow=true;
  Object.assign(sunlight.shadow.camera,{left:-18,right:18,top:18,bottom:-18,near:.5,far:56});
  sunlight.shadow.camera.updateProjectionMatrix();
  sunlight.shadow.mapSize.setScalar(fine?2048:1024);sunlight.shadow.radius=3;sunlight.shadow.bias=-.00035;sunlight.shadow.normalBias=.022;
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
  // The riders take the right-hand side: the shoulder (fog line to the edge) and
  // the right half of the car lane. Oncoming traffic would use the left lane.
  const yellow=-3.3,leftEdge=-6.9,shift=leftEdge+4;
  ribbon(leftEdge,4,0xb9bfd0,0,asphaltMap);
  // Use moving, narrow sky reflections across the tidal water.
  const waterTexture=asphaltMap.clone();
  waterTexture.repeat.set(.54,5);
  ribbon(-85+shift,-6+shift,0x6d9cb0,-.23,waterTexture);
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
  ribbon(-6.35+shift,-5.87+shift,0x756348,-.19);
  ribbon(-6+shift,leftEdge,0xe9efc2,-.04,grassMap);ribbon(4,86,0xe9efc2,-.04,grassMap);
  for(const k of [-1,1])ribbon(yellow+.055*k,yellow+.118*k,0xeeb94a,.015);
  // Fog line between the car lane and the shoulder, and the far edge line.
  ribbon(0,.12,0xfff4d8,.014);ribbon(leftEdge+.32,leftEdge+.43,0xfff4d8,.014);
  ribbon(4,4.36,0xb8a07b,.005);ribbon(leftEdge-.36,leftEdge,0xb8a07b,.005);
  // Bake rigid scenery into one vertex-coloured mesh per reusable object.
  function bake(root,style=0,amount=1){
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
   return new T.Mesh(geo,rim(new T.MeshLambertMaterial({vertexColors:true,side:T.DoubleSide}),style,amount,false))
  }
  function model(draw,style=0,amount=1){const p=new T.Group();draw(p);return bake(p,style,amount)}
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
  },1,1.4);
  const pier=model(p=>{
   box(p,bark,0,.06,0,1.96,.16,10);
   for(let i=-4;i<=4;i+=2)for(let k of [-1,1])bar(p,bark,[k*.9,-1,i],[k*.9,.61,i],.086)
  },1);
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
  },2,1.3)}
  const chapel=farm(true),barn=farm(false);
  const field=model(p=>{
   for(let j=0;j<12;j++)box(p,j%2?0xa4913a:0x978637,0,.06,j*1.6,12,.27,.84)
  },3);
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
  scatterLine(oak,11,6.9,12);scatterLine(oak,22,-5.65+shift,6);
  scatterLine([boat],32,-22+shift,5);scatterLine([pier],41,-10.8+shift,4);
  scatterLine([grass],5,-5.12+shift,21);scatterLine([fence],6,5.15,21);
  scatterLine([field],12,8.4,11);
  scatterLine(oak,13,25,10);
  const arches=[...gates,{at:finish,name:'FINISH'}].map(({at,name},i)=>{
   const p=bundle(world);
   const mid=(leftEdge+4)/2,half=(4-leftEdge)/2+.08;
   for(const k of [-1,1]){
    box(p,ink,0,2.52,mid+k*half,.56,5.04,.48);
    box(p,i===1?gold:ruby,0,1.3,mid+k*half,.58,2.5,.5)
   }
   box(p,ink,0,4.91,mid,.54,1.16,2*half+.6);
   const sign=decal(p,name.toUpperCase(),-.29,4.9,mid,5.12,.88);
   sign.rotation.y=-Math.PI/2;
   for(let j=0;j<33;j++)box(p,j%2?white:ink,0,.031,leftEdge+.17+j/3,.31,.028,.333);
   batch(p);return {p,at}
  });
  const cyclists=new Map();
  // Road hazards: a lifted diesel pickup, walkers, squirrels and coal smoke.
  const capsule=new T.CapsuleGeometry(1,1,4,10);
  // A capsule hanging from its pivot (hip or shoulder).
  function limb(p,c,x,y,z,r,len){const m=add(p,new T.Mesh(capsule,material(c)),x,y-len/2,z);m.scale.set(r,len/3,r);return m}
  function pickup(){
   const p=bundle(world),body=bundle(p),paint=0x9c1a1f,chrome=0xd5dae3,glass=0x141b24;
   // Lifted: tall tyres, visible frame, then the body.
   const tyres=[];
   for(const x of [-1.75,1.6])for(const k of [-1,1]){
    const w=bundle(p,x,.48,k*.86);
    bar(w,0x1a1b1f,[0,0,-.17],[0,0,.17],.48);bar(w,chrome,[0,0,k*.15],[0,0,k*.19],.27);
    for(let j=0;j<6;j++)box(w,0x101114,.47*cos(j*1.047),.47*sin(j*1.047),0,.09,.09,.38).rotation.z=j*1.047;
    tyres.push(w)
   }
   box(p,0x15161a,0,.78,0,4.6,.16,1.3);
   box(body,paint,0,1.25,0,5.6,.62,1.96);
   box(body,paint,1.98,1.66,0,1.6,.24,1.9);
   box(body,paint,.42,1.99,0,1.56,.86,1.9);
   box(body,glass,.42,2.08,0,1.4,.6,1.94);
   box(body,glass,1.2,2.02,0,.08,.5,1.7).rotation.z=-.5;
   box(body,glass,-.36,2.06,0,.06,.52,1.7);
   for(const k of [-1,1]){
    box(body,paint,-1.62,1.72,k*.93,2.36,.32,.1);
    box(body,chrome,2.83,1.0,k*.62,.06,.14,.5);
    box(body,0xfff3c2,2.82,1.42,k*.72,.06,.16,.32,false,true);
    box(body,0xd2202c,-2.82,1.48,k*.82,.06,.28,.2,false,true);
    // Twin stacks behind the cab.
    bar(body,chrome,[-.5,1.5,k*.72],[-.5,2.95,k*.72],.075);
    bar(body,0x141414,[-.5,2.95,k*.72],[-.62,3.06,k*.72],.08);
    box(body,0x111,.9,2.0,k*1.0,.18,.1,.06)
   }
   box(body,0x2a2a2a,2.84,1.3,0,.08,.4,1.3);
   for(let j=-2;j<=2;j++)box(body,chrome,2.86,1.3+j*.07,0,.04,.025,1.24);
   box(body,chrome,2.95,.9,0,.22,.2,2.04);box(body,chrome,-2.9,.92,0,.18,.18,2.0);
   box(body,paint,-2.8,1.62,0,.08,.46,1.9);
   decal(body,'BIG DIESEL',-2.85,1.62,0,1.3,.28,'#e8e8e8').rotation.y=-Math.PI/2;
   for(let j=-2;j<=2;j++)box(body,0xffb41f,.5,2.46,j*.24,.16,.08,.14,false,true);
   const rant=decal(p,'#@!%!',0,3.6,0,1.6,.5,'#ff3b30','#111',true);
   p.traverse(m=>{if(m.isMesh){m.castShadow=true}});
   return {p,body,tyres,rant}
  }
  const shirts=[0x3d7bd9,0xe0533a,0x48a868,0xf0c040,0x8a4fc0,0xeeeeee],trousers=[0x2a3550,0x3b3b3b,0x6b5a45,0x1d2633];
  function walker(i){
   const p=bundle(world),body=bundle(p),skin=[0xe9a170,0x8d5a3b,0xf3c49c,0xc68642][i%4];
   const legs=[-1,1].map(k=>{const hip=bundle(body,0,.92,k*.1);limb(hip,trousers[i%4],0,0,0,.075,.9);box(hip,0x222,.05,-.88,0,.26,.08,.11);return hip});
   const torso=new T.Mesh(capsule,material(shirts[i%6]));add(body,torso,0,1.25,0);torso.scale.set(.17,.2,.21);
   orb(body,skin,0,1.68,0,.11,.13,.11);orb(body,[0x2a1b12,0x111,0x7a5530,0x3a2414][i%4],-.02,1.74,0,.12,.1,.12);
   const arms=[-1,1].map(k=>{const sh=bundle(body,0,1.47,k*.25);limb(sh,shirts[i%6],0,0,0,.055,.62);return sh});
   const phone=box(arms[1],0x111,.12,-.58,0,.03,.14,.08);
   p.traverse(m=>{if(m.isMesh)m.castShadow=true});
   return {p,body,legs,arms,phone}
  }
  function squirrel(){
   const p=bundle(world),body=bundle(p),fur=0x8a7462,belly=0xd9c7a8;
   orb(body,fur,0,.13,0,.15,.09,.08);orb(body,belly,.03,.1,0,.11,.06,.065);
   orb(body,fur,.15,.2,0,.07,.065,.06);orb(body,0x111,.21,.21,.035,.012);orb(body,0x111,.21,.21,-.035,.012);
   for(const k of [-1,1])orb(body,fur,.13,.27,k*.035,.02,.035,.015);
   const tail=bundle(body,-.13,.15,0);
   [[-.05,.06,.07],[-.08,.16,.08],[-.05,.26,.085],[.02,.32,.075]].forEach(([x,y,r])=>orb(tail,0x9a8572,x,y,0,r,r*1.15,r*.8));
   p.traverse(m=>{if(m.isMesh)m.castShadow=true});
   return {p,body,tail}
  }
  const puff=document.createElement('canvas');puff.width=puff.height=64;
  {const g=puff.getContext('2d'),grad=g.createRadialGradient(32,32,2,32,32,31);grad.addColorStop(0,'rgba(30,28,26,.95)');grad.addColorStop(.55,'rgba(25,24,22,.55)');grad.addColorStop(1,'rgba(20,20,20,0)');g.fillStyle=grad;g.fillRect(0,0,64,64)}
  const puffMap=new T.CanvasTexture(puff);
  const puffs=Array.from({length:90},()=>{const m=new T.Sprite(new T.SpriteMaterial({map:puffMap,color:0x3a3632,transparent:true,depthWrite:false}));m.visible=false;world.add(m);return m});
  const trucks=[],walkers=[],squirrels=[];
  return ()=>{
   const d=player.d,aspect=innerWidth/innerHeight;
   const bend=roadCurve(d),base=roadHeight(d);
   // Exaggerate the grade so climbs read on screen.
   const height=x=>(roadHeight(d+x)-base)*1.8;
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
    m.visible=x>=-10&&x<108&&(z>-8+shift||tidal);
    if(!m.visible)continue;
    anchor(m,x,z);
    if(m.isGroup){
     m.rotation.z=0;
     m.rotation.y=Math.atan2(m.position.z-cam.position.z,m.position.x+5.5)
    }
    if(z===-22+shift){m.position.y-=.23+.08*sin(clock+at);m.rotation.y-=.83}


    if(z===5.15)m.rotation.y=-Math.atan((side(x+6)-side(x))/6)
   }
   for(const {p,at} of arches){p.visible=at-d<104&&at-d>-8;if(p.visible)anchor(p,at-d,0)}
   for(const obj of cyclists.values())obj.p.visible=false;
   for(const r of rows){
    const kind=0,key=[r.id,chosen].join('/');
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
   // Hazards follow the same road anchor as the riders.
   let ti=0,wi=0,si=0;
   for(const pool of [trucks,walkers,squirrels])for(const o of pool)o.p.visible=false;
   for(const h of hazards){
    if(h.state==='done'||h.state==='waiting')continue;
    const x=h.d-d;
    if(x<-8||x>100)continue;
    const z=(h.x-1.5)*1.44;
    if(h.type==='truck'){
     const o=trucks[ti]??=pickup();ti++;
     o.p.visible=true;anchor(o.p,x,z);
     o.body.rotation.x=h.state==='cutting'?.04*sin(h.t*3):0;o.body.position.y=.015*sin(clock*31);
     for(const w of o.tyres)w.rotation.z=-h.d/.48;
     o.rant.visible=h.honk&&h.state!=='gone';o.rant.position.y=3.6+.06*sin(clock*12)
    }else if(h.type==='walker'){
     const o=walkers[wi]??=walker(wi+h.at%4|0);wi++;
     o.p.visible=true;anchor(o.p,x,z);o.p.rotation.y+=h.dir>0?-Math.PI/2:Math.PI/2;
     const swing=h.moving?.45*sin(h.t*5.6):0;
     o.legs.forEach((l,k)=>l.rotation.z=k?swing:-swing);o.arms.forEach((a,k)=>a.rotation.z=k?(h.moving?-swing*.7:1.1):swing*.7);
     o.body.position.y=h.moving?.025*Math.abs(sin(h.t*5.6)):0
    }else{
     const o=squirrels[si]??=squirrel();si++;
     o.p.visible=true;anchor(o.p,x,z);o.p.rotation.y+=h.dir>0?-Math.PI/2:Math.PI/2;
     o.body.position.y=.09*Math.abs(sin(h.t*16));o.tail.rotation.z=.35*sin(h.t*9)
    }
   }
   puffs.forEach((m,i)=>{
    const s=smoke[smoke.length-1-i];
    m.visible=!!s&&s.d-d>-8&&s.d-d<100;
    if(!m.visible)return;
    const x=s.d-d,fade=1-s.t/s.life;
    m.position.set(x,height(x)+s.h,(s.x-1.5)*1.44+side(x));m.scale.setScalar(s.r*2.2);
    m.material.opacity=Math.min(1,s.t*4)*fade*.85
   });
   const lane=(player.follow-1.5)*1.44;
   cam.aspect=aspect;cam.fov=aspect<.9?66:51;
   const back=(aspect<.9?5.7:5.35)+player.attack*.37;
   // Shake decays quickly; it is set by contact and the finish line.
   const jolt=shake*shake*.09;
   cam.position.set(-back+jolt*(Math.random()-.5),2.36+height(-back)*.45+jolt*(Math.random()-.5),lane*.79+.18+jolt*(Math.random()-.5));
   cam.lookAt(7,.34+height(7)*.64,lane*.6+side(7)*.65);
   cam.updateProjectionMatrix();
   const panorama=$('#sky');
   panorama.hidden=false;C.style.background='transparent';
   const horizon=.5-(cam.position.y-.34-height(7)*.64)/(back+7)/(2*Math.tan(cam.fov*Math.PI/360));
   const skyHeight=Math.max(innerWidth*.38,innerHeight*.72);
   panorama.style.backgroundSize=skyHeight*3+'px '+skyHeight+'px';
   panorama.style.backgroundPosition=(50+10*sin(heading(d)))+'% '+(innerHeight*horizon-.86*skyHeight)+'px';
   const now=performance.now()/1000,dt=Math.min(.05,now-(lastFx||now));lastFx=now;
   if(state==='running')stepSparks(dt*raceRate);
   shake=Math.max(0,shake-dt*2.2);
   const pos=sparkGeo.attributes.position,col=sparkGeo.attributes.color;
   for(let i=0;i<sparkMax;i++){
    const p=sparks[i];
    if(!p){pos.setXYZ(i,0,-50,0);continue}
    const x=p.d-d,fade=1-p.t/p.life;
    pos.setXYZ(i,x,height(x)+p.h+.03,(p.x-1.5)*1.44+side(x));col.setXYZ(i,p.r*fade,p.g*fade,p.b*fade)
   }
   pos.needsUpdate=col.needsUpdate=true;
   post(world,cam)
  }
 }
 // Separate rig for the victory cutaway. The two frame sections pivot at
 // the top tube. Keep the hands attached to the moving grips.
 function victoryStage(id,kind){
  const set=new T.Scene(),cam=new T.PerspectiveCamera(40,1,.05,35);
  set.add(new T.HemisphereLight(0xffeee0,0x937396,1.6));
  const key=new T.DirectionalLight(0xffdfbf,2.2);key.position.set(-3,6,4);set.add(key);
  const rig=cyclist(id,kind,true);
  const {p,parts,body,torso,rear,front,shade}=rig;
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
   body.place(-pitch+.05-.2*kneeUp);
   rear.rotation.z=front.rotation.z=-9*t/(1+2*t)+crack*3;
   shade.scale.x=1-.42*lift;
   const height=.825+1.22*lift-.9*slam+.66*cheer;
   for(let i=0;i<2;i++){
    const dir=i*2-1,k=-dir,half=halves[i];
    half.position.set(.12+dir*(.23*crack+.04*cheer),height+.08*cheer*sin(10*t+dir),.055*lift);
    half.rotation.z=dir*(-.96*crack+1.55*cheer);
    half.updateMatrix();
    const swing=Math.sin(Math.PI*off),up=i?kneeUp:0;
    const ankle=mix([-.06,.34-dir*.17,-dir*.115],[.07+.29*dir,.08,-.46],off);
    if(!i){ankle[0]-=.64*swing;ankle[1]+=1.04*swing}
    ankle[0]-=.14*up;ankle[1]+=.58*up;ankle[2]+=.39*up;
    const pelvis=[hip[0]+dir*.103*turn,hip[1],hip[2]-dir*.1*(1-turn)];
    body.leg(k,pelvis,ankle,[ankle[0]+.053*(1-turn),ankle[1]-.029,ankle[2]-.053*turn],-.11,turn,.235*up);
    const shoulder=body.shoulder(k);
    const grip=vec(dir*.258,dir*.018,0).applyQuaternion(half.quaternion).add(half.position);
    const fist=mix([.588,.925,k*.195],grip.toArray(),step(t,.38,1.24));
    const elbow=mix(shoulder,fist,.5);
    const flex=Math.sqrt(Math.max(.001,.365**2-vec(...shoulder).distanceToSquared(vec(...fist))*.25));
    elbow[0]+=dir*flex*turn;elbow[1]-=.12*(1-turn);elbow[2]-=.05;
    body.arm(k,shoulder,elbow,fist)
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
  const kind=0,key=String(winner.id);
  if(!ceremonies.has(key))ceremonies.set(key,victoryStage(winner.id,kind));
  ceremonies.get(key)(t)
 }
 let chaseView;
 return function render(winner,t){
  if(winner)$('#sky').hidden=true;
  if(winner){drawCelebration(winner,t);return}
  chaseView??=makeChase();chaseView()
 }
}

