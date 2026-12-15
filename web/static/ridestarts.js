// Starting values on the Add a ride forms (ridestarts.go), for the public
// pages (before site.js) and the admin (with photos.js). A form with
// data-starts holds each weekday's start time, place, pace groups and level;
// picking a date fills them in, but only into fields that are empty or
// still hold the page's own value (a new form's 8:00, or what this filled
// in before), never into anything typed.
function fillStarts(){
  document.querySelectorAll('form[data-starts]').forEach(function(f){
    var starts={};try{starts=JSON.parse(f.dataset.starts)||{}}catch(x){}
    var date=f.querySelector('input[name=date]');if(!date)return;
    var fresh=f.hasAttribute('data-fresh'),own={};
    function val(n){
      if(n==='level')return [].filter.call(f.querySelectorAll('input[name=level]'),function(c){return c.checked}).map(function(c){return c.value}).join(' ');
      var e=f.elements[n];return e?e.value:'';
    }
    function set(n,v){
      if(n==='level'){var on=v.split(' ');f.querySelectorAll('input[name=level]').forEach(function(c){c.checked=on.indexOf(c.value)>=0})}
      else{var e=f.elements[n];if(!e)return;e.value=v;if(e.value!==v)return}
      own[n]=val(n);
      var e=n==='level'?f.querySelector('input[name=level]'):f.elements[n];
      if(e)e.dispatchEvent(new Event('change',{bubbles:true}));
    }
    var start={}; // what each field held before anything was filled in
    ['time','place','pace','level'].forEach(function(n){var v=val(n);if(fresh||v===''){own[n]=v;start[n]=v}});
    date.addEventListener('change',function(){
      var d=new Date(date.value+'T12:00:00');if(isNaN(d))return;
      if(f.elements.kind&&f.elements.kind.value)return;
      var s=starts[d.getDay()]||{};
      [['time',s.time],['place',s.place],['pace',s.pace],['level',s.level]].forEach(function(p){
        var n=p[0];
        if(!(n==='level'?f.querySelector('input[name=level]'):f.elements[n])||!(n in own))return;
        var cur=val(n);if(cur!==''&&cur!==own[n])return; // typed in: leave it
        var v=p[1]||start[n]; // nothing for this weekday: back to how it started
        if(v!==cur)set(n,v);
      });
    });
  });
}
// Both creation forms use the same optional controls. Keep values on screen
// changes, but never submit a hidden ride field as part of a different event.
function rideOptions(f){
  var row=f.querySelector('.more-row'),fields=f.elements;
  var options=Array.from(f.querySelectorAll('[data-more]')).map(function(box){
    var key=box.dataset.more,button=row.querySelector('[data-more-for="'+key+'"]');
    var inputs=Array.from(box.querySelectorAll('input[name],select,textarea'));
    var option={key:key,box:box,button:button,inputs:inputs,open:false};
    button.addEventListener('click',function(){
      option.open=true;
      show();
      var first=inputs.find(function(i){return i.getClientRects().length});
      if(first)first.focus();
    });
    return option;
  });
  // Recognise the same link shapes as parseRoute. The server validates
  // the submitted route; typing or pasting a link needs no network call.
  function hasRoute(){
    var v=fields.route.value.trim();
    return /^(?:(?:https?:\/\/)?(?:www\.)?strava\.com\/routes\/)?\d{1,20}(?:[/?#].*)?$/.test(v)||
      /^(?:https?:\/\/)?(?:www\.)?ridewithgps\.com\/(?:routes|trips)\/\d{1,12}(?:[/?#].*)?$/.test(v)||
      /^(?:https?:\/\/[^/]+)?\/calendar\/route\/gpx-[0-9a-f]{16}(?:\/gpx|\/)?$/.test(v);
  }
  function filled(i){
    if(i.type==='checkbox'||i.type==='radio')return i.checked&&i.value!=='';
    return i.value.trim()!=='';
  }
  var details=fields.details,placeholder=details.placeholder,wasRide=fields.kind.value==='';
  function show(){
    var kind=fields.kind.value,ride=kind==='',virtual=fields.virtual.checked;
    var outdoor=ride||kind==='clinic'||kind==='other',selected=hasRoute();
    var community=fields.official?fields.official.value==='no':fields.unofficial.checked;
    var allowed={
      route:outdoor&&!virtual,place:!virtual&&(!ride||selected),leaders:!ride||virtual||selected,
      strava:outdoor,
      pace:ride,level:ride,bike:ride&&!virtual,host:community,site:community
    };
    fields.name.placeholder=ride?'Saturday coffee ride':{meeting:'Club meeting',social:'Holiday party',clinic:'Bike handling clinic',other:'Event name'}[kind];
    details.placeholder=ride?placeholder:'What’s planned?';
    fields.zwift.closest('label').hidden=!ride;
    fields.zwift.disabled=!ride;
    options.forEach(function(o){
      // A ride start and leader are not a meeting venue and host. Keep
      // each draft if the creator switches back to the previous type.
      if(ride!==wasRide&&(o.key==='place'||o.key==='leaders')){
        var previous=o.other||[];
        o.other=o.inputs.map(function(i){return i.value});
        o.inputs.forEach(function(i,n){i.value=previous[n]||''});
        o.open=false;
      }
      var available=allowed[o.key]!==false;
      if(available&&o.inputs.some(filled))o.open=true;
      o.box.hidden=!available||!o.open;
      o.button.hidden=!available||o.open;
      o.inputs.forEach(function(i){i.disabled=!available});
    });
    wasRide=ride;
    row.hidden=!row.querySelector('button:not([hidden])');
  }
  fields.route.addEventListener('input',show);
  f.addEventListener('change',show);
  show();
}

if(document.readyState==='loading')document.addEventListener('DOMContentLoaded',fillStarts);else fillStarts();
