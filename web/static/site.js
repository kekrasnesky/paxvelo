(function(){
  var d=document,root=d.documentElement;

  // iPhones show a button's pressed look (:active) only on a page that
  // listens for touches.
  d.addEventListener('touchstart',function(){},{passive:true});

  // Signed in (signin.go sets pv_in: "KK|Karl", "|ph=<file>", "|dark"):
  // the home page's My Membership card goes by it. The header shows nothing
  // extra; the home page stays the same for everyone.
  var mark=d.cookie.match(/(?:^|; )pv_in=([^;]+)/);

  // Phone menu. It covers the page, so while it's open everything behind it is
  // inert (keyboard and screen readers stay in the menu) and focus starts on
  // its first link.
  var burger=d.querySelector('.burger'),nav=d.getElementById('nav');
  var behind=[d.querySelector('.skip'),d.querySelector('.hdr .logo'),d.getElementById('main'),d.querySelector('.ftr')];
  function setMenu(open){
    root.classList.toggle('menu-open',open);
    if(!open)setDD(false); // Info stays shut until tapped; closing the menu closes it too (an open Info keeps the header from sliding away)
    behind.forEach(function(el){if(el)el.inert=open});
    if(burger){burger.setAttribute('aria-expanded',open);burger.setAttribute('aria-label',open?'Close menu':'Open menu')}
  }
  if(burger)burger.addEventListener('click',function(){
    var open=!root.classList.contains('menu-open');
    setMenu(open);
    if(open&&nav)nav.querySelector('a,button').focus();
  });
  // Widening the window past phone size hides the burger, so close the menu with it
  if(window.matchMedia)matchMedia('(min-width:768px)').addEventListener('change',function(m){if(m.matches)setMenu(false)});

  // Info dropdown
  var dd=d.querySelector('.dd'),ddBtn=dd&&dd.querySelector('.dd-btn');
  function setDD(open){if(dd){dd.classList.toggle('open',open);ddBtn.setAttribute('aria-expanded',open)}}
  if(ddBtn){
    ddBtn.addEventListener('click',function(e){e.stopPropagation();setDD(!dd.classList.contains('open'))});
    d.addEventListener('click',function(e){if(!dd.contains(e.target)&&!(burger&&burger.contains(e.target)))setDD(false)});
    // Tabbing on past the last link closes it too
    dd.addEventListener('focusout',function(e){if(e.relatedTarget&&!dd.contains(e.relatedTarget))setDD(false)});
  }
  d.addEventListener('keydown',function(e){
    if(e.key!=='Escape')return;
    if(root.classList.contains('menu-open')){setMenu(false);if(burger)burger.focus()}
    if(dd&&dd.contains(d.activeElement)&&d.activeElement!==ddBtn)ddBtn.focus(); // back to Info, not lost
    setDD(false);
  });
  // A page set to fold (fold: yes, like Our Rides): on a phone each ## section
  // shows only its heading and its level tags, and a tap opens the rest. A
  // link to a section (#tuesday-night-ride) opens it.
  var fold=d.querySelector('.page-fold');
  if(fold&&window.matchMedia&&matchMedia('(max-width:767px)').matches){
    fold.classList.add('folds');
    var folds=[];
    fold.querySelectorAll('section.section').forEach(function(s){
      var h=s.querySelector('h2');if(!h||!s.id)return;
      var body=d.createElement('div'),btn=d.createElement('button'),keep=h.nextElementSibling;
      if(!(keep&&keep.tagName==='P'&&keep.querySelector('.lvl')))keep=null;
      body.className='fold-body';body.id=s.id+'-more';body.hidden=true;
      for(var n=(keep||h).nextSibling;n;){var next=n.nextSibling;body.appendChild(n);n=next}
      s.appendChild(body);
      btn.type='button';btn.className='fold-btn';btn.setAttribute('aria-expanded','false');btn.setAttribute('aria-controls',body.id);
      while(h.firstChild)btn.appendChild(h.firstChild);
      btn.insertAdjacentHTML('beforeend','<svg viewBox="0 0 12 7" aria-hidden="true"><path d="M1 1l5 5 5-5"/></svg>');
      h.appendChild(btn);
      function set(open){body.hidden=!open;btn.setAttribute('aria-expanded',open)}
      btn.addEventListener('click',function(){set(body.hidden)});
      folds.push({s:s,set:set});
    });
    function openHash(){
      var id=decodeURIComponent(location.hash.slice(1)),t=id&&d.getElementById(id);if(!t)return;
      folds.forEach(function(f){if(f.s.contains(t)){f.set(true);t.scrollIntoView()}});
    }
    openHash();addEventListener('hashchange',openHash);
  }

  // Same-page actions reuse the server's rendered controls and validation.
  // Keep real forms for browsers without scripts. Never retry a POST on error.
  async function postPage(f,body,url,headers){
    var r=await fetch(url||f.action,{method:'POST',headers:headers,body:body||new URLSearchParams(new FormData(f))});
    var page=new DOMParser().parseFromString(await r.text(),'text/html');
    var error=page.querySelector('.cal-err,.msg.err');
    if(error&&error.textContent.trim()&&!error.closest('#dues'))throw new Error(error.textContent.trim());
    if(!r.ok)throw new Error('Couldn’t save. Try again.');
    return page;
  }
  function swap(page,selector){
    var old=d.querySelector(selector),fresh=page.querySelector(selector);
    if(!old||!fresh)throw new Error('Couldn’t update this view. Check your sign-in.');
    old.replaceWith(fresh);
    return fresh;
  }
  function inPlace(selector,update,skip){
    if(!window.fetch||!window.DOMParser)return;
    d.addEventListener('submit',async function(e){
      var f=e.target;
      if(e.defaultPrevented||!f.matches(selector)||(skip&&skip(f)))return;
      e.preventDefault();
      if(f.hasAttribute('aria-busy'))return;
      f.setAttribute('aria-busy','true');
      var button=e.submitter;
      if(button)button.setAttribute('data-pending','');
      try{await update(f,button)}
      catch(err){toast(err instanceof TypeError?'Couldn’t save. Check your connection.':err.message,true)}
      finally{f.removeAttribute('aria-busy');if(button)button.removeAttribute('data-pending')}
    });
  }

  // A kit piece's − and + beside How many (on the cart page they're buttons that save).
  d.querySelectorAll('.kit-qty').forEach(function(q){var n=q.querySelector('input');
    q.addEventListener('click',function(e){var b=e.target.closest('[data-step]');if(!b)return;
      n.value=Math.max(+n.min,Math.min(+n.max,(parseInt(n.value,10)||1)+(+b.dataset.step)))})});
  // A kit piece's 3D button (kit3d.go): the first press loads kit3d.js and
  // the model, then it switches between the 3D view and the photo.
  d.querySelectorAll('[data-kit3d]').forEach(function(b){b.addEventListener('click',function(){
    var box=b.parentNode,on=b.getAttribute('aria-pressed')!=='true';
    b.setAttribute('aria-pressed',on);box.classList.toggle('kit-3d-on',on);
    if(!on||b._v)return;
    var fail=function(){box.classList.remove('kit-3d-on');b.remove()};
    b._v=new Promise(function(ok,no){if(window.kit3d)return ok();
      var s=d.createElement('script');s.src='/static/kit3d.js?v=__V__';s.onload=ok;s.onerror=no;d.head.appendChild(s)})
      .then(function(){return window.kit3d(box,b.dataset.kit3d,b.dataset.print)}).catch(fail)})});
  // Delegate so newly rendered quantity rows work too.
  d.addEventListener('change',function(e){
    if(e.target.matches('.kit-qty-form input[name=n]'))e.target.form.querySelector('.kit-update').click();
  });
  // The kit's cart drawer: Cart in the store's bar opens it over the page;
  // Esc, the close button or a tap outside closes it. Without scripts Cart
  // goes to the cart page.
  var drawer=d.getElementById('cart');
  if(drawer&&drawer.classList.contains('kit-drawer')){
    var panel=drawer.querySelector('.kit-drawer-panel'),opener=null;
    var shut=function(){drawer.hidden=true;drawer.classList.remove('open');if(opener)opener.focus();
      if(/[?&]added=1/.test(location.search))history.replaceState(null,'',location.pathname+location.search.replace(/[?&]added=1/,'').replace(/^&/,'?'))};
    d.querySelectorAll('[data-cart]').forEach(function(b){b.addEventListener('click',function(e){
      if(e.button||e.ctrlKey||e.metaKey||e.shiftKey||e.altKey)return;
      e.preventDefault();opener=b;drawer.hidden=false;drawer.classList.add('open');panel.focus()})});
    drawer.addEventListener('click',function(e){if(e.target.closest('[data-close]')){e.preventDefault();shut()}});
    d.addEventListener('keydown',function(e){if(e.key==='Escape'&&!drawer.hidden)shut()});
    if(!drawer.hidden)panel.focus();
  }

  // Update the cart without resetting the product options, the drawer
  // scroll position or a note that the member is still writing.
  inPlace('.kit-buy,.kit-qty-form,.kit-note-form,form[action="/kit/remove"]',async function(f,button){
    var shop=d.querySelector('article.kit');
    if(shop.hasAttribute('aria-busy'))return;
    var body=new URLSearchParams(new FormData(f));
    if(button&&button.name)body.set(button.name,button.value);
    shop.setAttribute('aria-busy','true');
    try{
      var page=await postPage(f,body);
      if(!page.querySelector('.kit-cart-btn'))throw new Error('Check your sign-in to update the cart.');
      if(shop.matches('.kit-cartpage')){
        var old=shop.querySelector('.kit-cart-grid'),next=page.querySelector('.kit-cart-grid,.kit-empty-cart');
        if(!next)throw new Error('Couldn’t update the cart.');
        var note=old.querySelector('.kit-note-form'),fresh=next.querySelector('.kit-note-form');
        if(note&&fresh)fresh.replaceWith(note);
        var index=Array.from(old.querySelectorAll('.kit-cline')).indexOf(f.closest('.kit-cline'));
        old.replaceWith(next);
        shop.querySelectorAll(':scope > .cal-msg').forEach(function(m){m.remove()});
        if(index>=0&&f.matches('.kit-qty-form')){
          var row=next.querySelectorAll('.kit-cline')[index];
          var target=row&&row.querySelector(button&&button.name?'button[aria-label="'+button.getAttribute('aria-label')+'"]':'input[name=n]');
          if(target)target.focus({preventScroll:true});
        }
        toast('Cart updated');
      }else{
        var freshPanel=page.querySelector('.kit-drawer-panel');
        if(!freshPanel)throw new Error('Couldn’t update the cart.');
        var lines=panel.querySelector('.kit-dlines'),top=lines?lines.scrollTop:0;
        panel.replaceChildren(...freshPanel.childNodes);
        if(f.matches('.kit-buy')){
          opener=button;drawer.hidden=false;drawer.classList.add('open');
        }else{
          panel.querySelector('h2').textContent='Your cart';
          lines=panel.querySelector('.kit-dlines');
          if(lines)lines.scrollTop=top;
        }
        if(!drawer.hidden)panel.focus({preventScroll:true});
        var cards=page.querySelectorAll('.kit-card,.kit-pdp-info');
        shop.querySelectorAll('.kit-card,.kit-pdp-info').forEach(function(card,i){
          var badge=cards[i]&&cards[i].querySelector('.kit-in'),old=card.querySelector('.kit-in');
          if(old)old.remove();
          if(badge)card.querySelector('.kit-price').after(badge);
        });
      }
      var cart=shop.querySelector('.kit-cart-btn'),updated=page.querySelector('.kit-cart-btn');
      cart.replaceChildren(...updated.childNodes);
      cart.setAttribute('aria-label',updated.getAttribute('aria-label'));
    }finally{shop.removeAttribute('aria-busy')}
  });

  // The header slides away while you scroll down the page and comes back as
  // soon as you scroll up, so phones get the whole screen for reading. It
  // stays while a menu is open or something in it has focus.
  var hdr=d.querySelector('.hdr'),lastY=scrollY,ticking=false;
  function onScroll(){
    ticking=false;
    var y=scrollY,hide=y>lastY&&y>120;
    if(Math.abs(y-lastY)<6)return; // ignore tiny jitters
    if(hide&&(root.classList.contains('menu-open')||(dd&&dd.classList.contains('open'))||hdr.querySelector(':focus-visible')))hide=false; // keyboard focus in it keeps it
    hdr.classList.toggle('hdr-hidden',hide);
    if(hide)setDD(false);
    lastY=y;
  }
  if(hdr)addEventListener('scroll',function(){if(!ticking){ticking=true;requestAnimationFrame(onScroll)}},{passive:true});

  // A page brought back by the Back button is restored exactly as it was left,
  // which would be with the menu still open after tapping one of its links
  addEventListener('pageshow',function(e){if(e.persisted){setMenu(false);setDD(false)}});

  // Instagram posts the site doesn't draw itself: load Instagram's script only
  // when they're about to scroll into view
  var insta=d.querySelectorAll('.insta-embeds');
  function loadInsta(){
    if(window.instgrm){window.instgrm.Embeds.process();return}
    if(d.getElementById('insta-js'))return;
    var s=d.createElement('script');s.id='insta-js';s.async=true;s.src='https://www.instagram.com/embed.js';d.body.appendChild(s);
  }
  if(insta.length){
    if('IntersectionObserver' in window){
      var seen=new IntersectionObserver(function(es){
        if(es.some(function(e){return e.isIntersecting})){seen.disconnect();loadInsta()}
      },{rootMargin:'400px'});
      insta.forEach(function(el){seen.observe(el)});
    }else loadInsta();
  }

  // Ride calendar: on touch screens the first tap on a ride in the month grid
  // opens its details card (hover does it elsewhere), and a second tap, or the
  // card's link, goes to the ride. Tapping anywhere else closes it.
  var popOpen=null;
  function closePop(){if(popOpen){popOpen.classList.remove('pop-open');popOpen=null}}
  if(d.querySelector('.cal-grid')){
    d.addEventListener('click',function(e){
      var item=e.target.closest('.cal-grid .cal-item');
      if(item!==popOpen)closePop();
      if(!item||!matchMedia('(hover:none)').matches)return;
      var ride=e.target.closest('.cal-ride');
      if(ride&&!item.classList.contains('pop-open')){e.preventDefault();item.classList.add('pop-open');popOpen=item}
    });
    d.addEventListener('keydown',function(e){if(e.key==='Escape')closePop()});
  }

  // Ride calendar: the month arrows (and the left and right arrow keys,
  // unless someone's typing) swap in the month before or after in place, so
  // the page stays where it is instead of jumping back to the top.
  var calMain=d.querySelector('.cal-main');
  if(calMain&&window.fetch&&window.DOMParser){
    var monthRequest=0;
    var calGo=function(url,push){
      var current=++monthRequest;
      closePop();
      calMain.setAttribute('aria-busy','true');
      fetch(url,{credentials:'same-origin'})
        .then(function(r){if(!r.ok)throw new Error(r.status);return r.text()})
        .then(function(html){
          if(current!==monthRequest)return;
          var nm=new DOMParser().parseFromString(html,'text/html').querySelector('.cal-main');
          if(!nm)throw new Error('no month');
          calMain.innerHTML=nm.innerHTML;
          rcPaint(); // the month's pop-up cards (Join ride on ride cards, below)
          if(push)history.pushState({cal:1},'',url);
        })
        .catch(function(){if(current===monthRequest)toast('Couldn’t load this month. Try again.',true)})
        .finally(function(){if(current===monthRequest)calMain.removeAttribute('aria-busy')});
    };
    calMain.addEventListener('click',function(e){
      var a=e.target.closest('.cal-nav a, .cal-list .cal-none a');
      if(!a||e.button||e.altKey||e.ctrlKey||e.metaKey||e.shiftKey)return;
      e.preventDefault();calGo(a.href,true);
    });
    window.addEventListener('popstate',function(){if(location.pathname==='/calendar')calGo(location.href,false)});
    d.addEventListener('keydown',function(e){
      if(e.altKey||e.ctrlKey||e.metaKey||e.shiftKey||e.defaultPrevented)return;
      if(e.key!=='ArrowLeft'&&e.key!=='ArrowRight')return;
      var t=e.target;if(t&&(t.isContentEditable||/^(INPUT|SELECT|TEXTAREA)$/.test(t.tagName)))return;
      var nav=calMain.querySelectorAll('.cal-nav a');
      if(nav.length===2)calGo(nav[e.key==='ArrowLeft'?0:1].href,true);
    });
  }

  // A page's contents list (computers, Our Rides): the section on screen is
  // marked as you scroll.
  var toc=d.querySelector('.toc');
  if(toc&&'IntersectionObserver' in window){
    var tocLinks={},seen={};
    toc.querySelectorAll('a').forEach(function(a){tocLinks[a.getAttribute('href').slice(1)]=a});
    var mark=function(){
      var cur=null;
      d.querySelectorAll('.page-body section.section').forEach(function(s){if(seen[s.id]&&!cur)cur=s.id});
      for(var id in tocLinks){if(id===cur)tocLinks[id].setAttribute('aria-current','true');else tocLinks[id].removeAttribute('aria-current')}
    };
    var io=new IntersectionObserver(function(es){es.forEach(function(e){seen[e.target.id]=e.isIntersecting});mark()},{rootMargin:'-80px 0px -55% 0px'});
    d.querySelectorAll('.page-body section.section').forEach(function(s){if(tocLinks[s.id])io.observe(s)});
  }

  // A ride's Share button: the phone's share sheet, or else the link copied
  var rideShare=d.querySelector('.ride-share');
  if(rideShare&&(navigator.share||navigator.clipboard)){
    rideShare.hidden=false;
    rideShare.addEventListener('click',function(){
      var url=location.href.split(/[?#]/)[0];
      if(navigator.share)navigator.share({title:d.querySelector('h1').textContent,url:url}).catch(function(){});
      else navigator.clipboard.writeText(url).then(function(){rideShare.lastChild.textContent='Link copied'});
    });
  }

  // My Calendar's Share link: the member's own address, by the phone's share
  // sheet or else copied, for someone without a sign-in (a spouse)
  var feedShare=d.querySelector('.my-feed-share');
  if(feedShare){
    feedShare.hidden=false;
    feedShare.addEventListener('click',function(){
      var url=feedShare.getAttribute('data-url');
      if(navigator.share)navigator.share({title:feedShare.getAttribute('data-title'),url:url}).catch(function(){});
      else if(navigator.clipboard)navigator.clipboard.writeText(url).then(function(){feedShare.textContent='Link copied'},function(){prompt('Copy this link',url)});
      else prompt('Copy this link',url);
    });
  }

  // The sign-in code box: one input (so the phone can fill it from Mail),
  // with its digits shown in six boxes.
  d.querySelectorAll('.code-box').forEach(function(box){
    var inp=box.querySelector('input'),cells=box.querySelectorAll('.code-cells i'),f=inp.form;
    function show(){
      var v=inp.value.replace(/\D/g,'').slice(0,6);
      if(inp.value!==v)inp.value=v;
      cells.forEach(function(c,i){c.textContent=v[i]||'';c.classList.toggle('cur',i===Math.min(v.length,5))});
      if(v.length===6&&f&&!f.dataset.sent&&box.dataset.typed)f.requestSubmit();
    }
    // Sent once: the sixth digit sends it, so a tap on Sign in after it doesn't send it again
    if(f){
      f.addEventListener('submit',function(e){if(f.dataset.sent){e.preventDefault();return}f.dataset.sent='1'});
      window.addEventListener('pageshow',function(e){if(e.persisted)delete f.dataset.sent});
    }
    box.classList.add('on');
    inp.addEventListener('input',function(){box.dataset.typed='1';show()});
    show();
  });

  // Ride forms remember the name typed, so a leader types it once per browser
  var NAME='pv-leader-name';
  function savedName(){try{return localStorage.getItem(NAME)||''}catch(e){return ''}}
  d.querySelectorAll('input[name=leader_name]').forEach(rememberLeader);
  function rememberLeader(el){
    if(!el.value)el.value=savedName();
    if(el.form)el.form.addEventListener('submit',function(){var v=el.value.trim();if(v)try{localStorage.setItem(NAME,v)}catch(e){}});
  }

  // Add to the Calendar keeps what was typed when My routes or Sign in is
  // opened from it (this tab only), and puts it back on the way back. A
  // route just added on My routes comes back in the address (?route=).
  var DRAFT='pv-ride-draft';
  d.querySelectorAll('form[data-draft]').forEach(function(f){
    var skip={ft:1,website:1,pin:1};
    function fields(){return [].filter.call(f.elements,function(e){return e.name&&!skip[e.name]&&!/^(hidden|search|submit|button)$/.test(e.type)})}
    f.querySelectorAll('[data-keep-draft]').forEach(function(el){el.addEventListener('click',function(){
      var o={};
      fields().forEach(function(e){if(e.type==='radio'||e.type==='checkbox')o[e.name+'='+e.value]=e.checked;else o[e.name]=e.value});
      try{sessionStorage.setItem(DRAFT,JSON.stringify({path:location.pathname,o:o}))}catch(x){}
    })});
    if(!f.hasAttribute('data-fresh'))return;
    var s=null;try{s=JSON.parse(sessionStorage.getItem(DRAFT));sessionStorage.removeItem(DRAFT)}catch(x){}
    if(!s||s.path!==location.pathname)return;
    var route=new URLSearchParams(location.search).get('route');
    fields().forEach(function(e){
      if(e.name==='route'&&route)return;
      if(e.type==='radio'||e.type==='checkbox'){var k=e.name+'='+e.value;if(k in s.o)e.checked=s.o[k]}
      else if(e.name in s.o)e.value=s.o[e.name];
    });
  });

  // Optional boxes on Add to the Calendar wait behind their buttons; one
  // with something in it shows.
  d.querySelectorAll('.more-row').forEach(function(row){
    var f=row.closest('form');row.hidden=false;
    f.querySelectorAll('[data-more]').forEach(function(box){
      var k=box.getAttribute('data-more'),btn=row.querySelector('[data-more-for="'+k+'"]');
      var filled=[].some.call(box.querySelectorAll('input:not([type=hidden]):not([type=search]),select,textarea'),function(i){return i.value.trim()!==''});
      if(filled||!btn){if(btn)btn.hidden=true;return}
      box.hidden=true;
      btn.addEventListener('click',function(){
        box.hidden=false;btn.hidden=true;
        var i=box.querySelector('input,select,textarea');if(i)i.focus();
      });
    });
  });

  // Keep the route-link draft and the ride's return link while editing GPX files.
  d.addEventListener('toggle',function(e){
    if(e.target.open&&e.target.matches('.route-rename'))e.target.querySelector('[name=name]').select();
  },true);
  d.addEventListener('keydown',function(e){
    var editor=e.target.closest('.route-rename[open]');
    if(editor&&e.key==='Escape'){editor.open=false;editor.querySelector('summary').focus()}
  });
  inPlace('.route-file,.route-rename form',async function(f){
    var file=f.elements.gpx,body=new FormData(f),status=f.querySelector('[role=status]');
    if(file){file.disabled=true;status.textContent='Uploading…'}
    try{
      var page=await postPage(f,file?body:new URLSearchParams(body),null,{'X-Route-List':'1'});
      var row=page.querySelector('.route-list [data-changed]');
      if(!row)throw new Error('Sign in again to change your routes.');
      d.querySelector('.my-page .route-list,.my-page > .cal-none').replaceWith(page.querySelector('.route-list'));
      row.querySelector('summary,.route-use')?.focus({preventScroll:true});
      row.scrollIntoView({block:'nearest'});
      toast(file?'Route added.':'Route renamed.');
    }finally{
      if(file){file.value='';file.disabled=false;status.textContent=''}
    }
  });
  inPlace('.route-add,.route-item form[action="/my-routes/remove"],.route-conns form[action$="/disconnect"]',async function(f){
    var route=d.querySelector('.route-add input[name=route]');
    var page=await postPage(f);
    if(!page.querySelector('.route-add'))throw new Error('Sign in again to change your routes.');
    var area=page.querySelector('.my-page');
    if(!f.matches('.route-add'))area.querySelector('input[name=route]').value=route.value;
    var msg=area.querySelector('.cal-msg');
    if(msg){toast(msg.textContent.trim());msg.remove()}
    swap(page,'.my-page');
  },function(f){return f.matches('.route-add')&&f.elements.back});

  // The Route box's picker (myroutes.go): the member's own routes, most
  // recent first, each with its shape. Picking one fills the box,
  // and the route shows above the button.
  d.querySelectorAll('[data-route-pick]').forEach(routePicker);
  function routePicker(wrap){
    var form=wrap.closest('form'),box=form&&form.querySelector('input[name=route]');
    if(!box)return;
    wrap.hidden=false;
    var open=wrap.querySelector('.route-pick-open'),panel=wrap.querySelector('.route-pick-panel'),
        find=panel.querySelector('input'),list=panel.querySelector('.route-pick-list'),
        chosen=wrap.querySelector('.route-chosen'),logo=wrap.querySelector('.rwgps-logo-t'),data=null,loading=null,NS='http://www.w3.org/2000/svg';
    function row(c,tag){
      var el=d.createElement(tag),mark=d.createElement('span'),text=d.createElement('span'),n=d.createElement('strong'),s=d.createElement('small');
      el.className='route-row';mark.className='route-mark';text.className='route-text';
      if(c.d){
        var svg=d.createElementNS(NS,'svg'),p=d.createElementNS(NS,'path'),dot=d.createElementNS(NS,'circle');
        svg.setAttribute('class','rc-shape');svg.setAttribute('viewBox','0 0 64 64');svg.setAttribute('aria-hidden','true');
        p.setAttribute('d',c.d);dot.setAttribute('cx',c.x||0);dot.setAttribute('cy',c.y||0);dot.setAttribute('r','3.4');
        svg.appendChild(p);svg.appendChild(dot);mark.appendChild(svg);
      }
      n.textContent=c.name;s.textContent=c.stats?c.stats+' · ':'';
      if(c.site==='Ride with GPS'&&logo)s.appendChild(logo.content.cloneNode(true));
      s.appendChild(d.createTextNode(c.site));
      text.appendChild(n);text.appendChild(s);el.appendChild(mark);el.appendChild(text);
      return el;
    }
    function load(){
      if(!loading)loading=fetch('/my-routes/pick',{credentials:'same-origin'}).then(function(r){return r.json()})
        .catch(function(){return {mine:[]}}).then(function(j){data=j;return j});
      return loading;
    }
    function showChosen(){
      var v=box.value.trim(),c=null;
      data.mine.forEach(function(x){if(x.url===v)c=x});
      chosen.textContent='';chosen.hidden=!c;
      if(c)chosen.appendChild(row(c,'div'));
    }
    function draw(){
      var q=find.value.trim().toLowerCase();
      list.textContent='';
      data.mine.filter(function(c){return !q||c.name.toLowerCase().indexOf(q)>=0}).forEach(function(c){
        var b=row(c,'button');b.type='button';b.setAttribute('aria-pressed',box.value.trim()===c.url?'true':'false');
        b.addEventListener('click',function(){box.value=c.url;toggle(false);showChosen();open.focus()});
        list.appendChild(b);
      });
      if(!list.firstChild){var p=d.createElement('p');p.className='cal-none';p.textContent=q?'No routes match.':'No routes yet.';list.appendChild(p)}
    }
    function toggle(on){
      panel.hidden=!on;open.setAttribute('aria-expanded',on?'true':'false');
      if(on)load().then(function(){draw();find.focus()});
    }
    open.addEventListener('click',function(){toggle(panel.hidden)});
    find.addEventListener('input',function(){if(data)draw()});
    find.addEventListener('keydown',function(e){
      if(e.key==='Enter'){e.preventDefault();var b=list.querySelector('button');if(b)b.click()}
      else if(e.key==='Escape'){toggle(false);open.focus()}
    });
    box.addEventListener('input',function(){if(data)showChosen()});
    var back=wrap.isConnected&&new URLSearchParams(location.search).get('route'); // a route just added on My routes
    if(back&&!form.hasAttribute('data-draft')){
      box.value=back;var det=wrap.closest('details');if(det)det.open=true;
      box.scrollIntoView({block:'center'});
    }
    if(box.value.trim())load().then(showChosen);
  }

  // RSVPs share one form on the event and the invitation page.
  inPlace('.rsvp-form,.rsvp-link',async function(f){
    var page=await postPage(f),section=f.closest('.rsvp-cal')?'.rsvp-cal':'article.rsvp';
    var area=swap(page,section);
    area.querySelector('.rsvp-saved')?.focus({preventScroll:true});
  });

  // A change of leader or status can affect the entire ride, including
  // available actions. Keep the live discussion, RSVP and Share controls.
  inPlace('.lead-form,.ride-manage-form',async function(f,button){
    var body=new URLSearchParams(new FormData(f));
    if(button&&button.name)body.set(button.name,button.value);
    var page=await postPage(f,body,button&&button.hasAttribute('formaction')?button.formAction:f.action);
    var ride=page.querySelector('.ride-page'),message=ride&&ride.querySelector('.ride-a > .cal-msg');
    if(!message)throw new Error('Couldn’t confirm the change. Check the ride.');
    message.remove();
    ride.querySelectorAll('[data-route-pick]').forEach(routePicker);
    ride.querySelectorAll('input[name=leader_name]').forEach(rememberLeader);
    ['#comments','.rsvp-cal','.ride-share'].forEach(function(selector){
      var live=d.querySelector(selector),target=ride.querySelector(selector);
      if(live&&target)target.replaceWith(live);
    });
    if(f.closest('details[open]')&&ride.querySelector('.ride-manage'))ride.querySelector('.ride-manage').open=true;
    swap(page,'.ride-page');
    ride.querySelectorAll('[data-left]').forEach(mailTimer);
    toast(message.textContent.trim());
  });

  // Check the scheduled email in place instead of reloading over a draft.
  d.querySelectorAll('[data-left]').forEach(mailTimer);
  function mailTimer(el){
    var end=Date.now()+(+el.getAttribute('data-left'))*1000;
    (function tick(){
      if(!el.isConnected)return;
      var s=Math.max(0,Math.round((end-Date.now())/1000));
      el.textContent=Math.floor(s/60)+':'+('0'+s%60).slice(-2);
      if(s>0){setTimeout(tick,1000);return}
      setTimeout(async function(){
        if(!el.isConnected)return;
        try{
          var r=await fetch(location.pathname,{cache:'no-store'});
          if(!r.ok)throw new Error(r.status);
          var page=new DOMParser().parseFromString(await r.text(),'text/html');
          if(!page.querySelector('.ride-page')||page.querySelector('.club-mail'))return tick();
          el.closest('.club-mail')?.remove();
          var sent=page.querySelector('.ride-manage-mail'),current=d.querySelector('.ride-manage-mail');
          if(sent&&current)current.replaceWith(sent);
        }catch(err){tick()}
      },25000);
    })();
  }

  // Forms that ask first (step down, cancel a ride): the question is in
  // data-confirm, on the form or the button pressed, since the page's
  // security policy won't run onsubmit=""
  d.addEventListener('submit',function(e){
    var q=(e.submitter&&e.submitter.getAttribute('data-confirm'))||e.target.getAttribute('data-confirm');
    if(q&&!confirm(q))e.preventDefault();
  },true); // before any delegated in-place submit handler

  // Waiver signatures: drawn with a finger, stylus or mouse (pointer events
  // cover all three). The strokes are kept as fractions of the box, so they
  // redraw sharply when the box changes size, and saved as a 600×300 PNG.
  // A form sent with "drawn" needs a drawing: "Can't draw?" takes it away,
  // leaving the typed name as the signature, as it is without JavaScript.
  d.querySelectorAll('.sig').forEach(function(box){
    var c=box.querySelector('canvas'),out=box.querySelector('input[name=signature_image]'),msg=box.querySelector('.sig-msg'),
      typeBtn=box.querySelector('.sig-type'),typed=box.querySelector('.sig-typed'),f=box.closest('form'),strokes=[],cur=null;
    var drawn=d.createElement('input');drawn.type='hidden';drawn.name='drawn';drawn.value='1';box.appendChild(drawn);
    box.hidden=false;
    function paint(ctx,w,h,line){
      ctx.clearRect(0,0,w,h);ctx.lineWidth=line;ctx.lineCap=ctx.lineJoin='round';ctx.strokeStyle='#1d1b1a';
      strokes.forEach(function(s){
        ctx.beginPath();ctx.moveTo(s[0][0]*w,s[0][1]*h);
        for(var i=1;i<s.length;i++)ctx.lineTo(s[i][0]*w,s[i][1]*h);
        if(s.length===1)ctx.lineTo(s[0][0]*w+.5,s[0][1]*h); // a dot
        ctx.stroke();
      });
    }
    function show(){var k=window.devicePixelRatio||1;paint(c.getContext('2d'),c.width,c.height,2.4*k)}
    function size(){
      var r=c.getBoundingClientRect(),k=window.devicePixelRatio||1;
      if(!r.width)return;
      c.width=Math.round(r.width*k);c.height=Math.round(r.height*k);show();
    }
    function save(){
      if(!strokes.length){out.value='';return}
      var o=d.createElement('canvas');o.width=600;o.height=300;
      paint(o.getContext('2d'),600,300,3.5);out.value=o.toDataURL('image/png');
      msg.textContent='';
    }
    function at(e){var r=c.getBoundingClientRect();return[Math.min(1,Math.max(0,(e.clientX-r.left)/r.width)),Math.min(1,Math.max(0,(e.clientY-r.top)/r.height))]}
    c.addEventListener('pointerdown',function(e){
      if(e.button>0)return;
      e.preventDefault();
      try{c.setPointerCapture(e.pointerId)}catch(err){} // keeps the stroke going past the edge; drawing works without it
      cur=[at(e)];strokes.push(cur);show();
    });
    c.addEventListener('pointermove',function(e){
      if(!cur)return;
      // The in-between points a fast finger makes, for smooth curves
      var pts=e.getCoalescedEvents?e.getCoalescedEvents():[];
      (pts.length?pts:[e]).forEach(function(p){cur.push(at(p))});show();
    });
    function end(){if(cur){cur=null;save()}}
    c.addEventListener('pointerup',end);c.addEventListener('pointercancel',end);
    box.querySelector('.sig-clear').addEventListener('click',function(){strokes=[];show();save()});
    typeBtn.addEventListener('click',function(){
      var off=!drawn.disabled;drawn.disabled=off;out.disabled=off;c.hidden=off;typed.hidden=!off;msg.textContent='';
      box.querySelector('.sig-clear').hidden=off;
      typeBtn.textContent=off?'Draw my signature instead':'Can’t draw? Sign with your typed name';
      if(!off)size();
    });
    // Runs before the join form's own submit handler, which is added below.
    if(f)f.addEventListener('submit',function(e){
      if(drawn.disabled||out.value)return;
      e.preventDefault();e.stopImmediatePropagation();
      msg.textContent='Sign in the box with your finger, a stylus or your mouse.';
      c.scrollIntoView({block:'center',behavior:'smooth'});
    });
    window.addEventListener('resize',size);
    var det=box.closest('details');if(det)det.addEventListener('toggle',size); // sized once it's shown
    size();
  });

  // The ride waiver and loaner forms: the button says it's working once the
  // form really goes (the signature box can stop it first), and a second
  // press does nothing. Coming back with the Back button resets it.
  d.querySelectorAll('form.ride-waiver').forEach(function(f){
    var b=f.querySelector('button[data-busy]');if(!b)return;var label=b.textContent;
    f.addEventListener('submit',function(e){
      if(b.disabled){e.preventDefault();return}
      setTimeout(function(){if(!e.defaultPrevented){b.disabled=true;b.textContent=b.dataset.busy}});
    });
    addEventListener('pageshow',function(){b.disabled=false;b.textContent=label});
  });

  // The home page's clip: not for phones saving data or people who turn
  // motion off (CSS hides it too), so it doesn't download for them.
  var heroVid=d.querySelector('.hero-video');
  if(heroVid&&((navigator.connection&&navigator.connection.saveData)||(window.matchMedia&&matchMedia('(prefers-reduced-motion: reduce)').matches))){heroVid.remove();heroVid=null}
  // It's AV1 only: a browser that can't play it (older iPhones and Macs), or a
  // computer when there's only a phone video, keeps the still under it.
  if(heroVid&&![].some.call(heroVid.querySelectorAll('source'),function(s){return (!s.media||!window.matchMedia||matchMedia(s.media).matches)&&heroVid.canPlayType(s.type)})){heroVid.remove();heroVid=null}
  // It plays only while it's on screen: scrolled past, it pauses, which saves
  // phones' battery and data.
  if(heroVid&&'IntersectionObserver' in window)new IntersectionObserver(function(es){
    es.forEach(function(e){if(e.intersectionRatio>=.15){var p=heroVid.play();if(p&&p.catch)p.catch(function(){})}else heroVid.pause()});
  },{threshold:[0,.15]}).observe(heroVid);

  // Keep one save in flight per form. A burst of changes sends only its
  // latest snapshot next. defaultChecked tracks the last confirmed state.
  async function saveSwitches(f){
    if(f.hasAttribute('aria-busy'))return;
    f.setAttribute('aria-busy','true');
    var boxes=Array.from(f.querySelectorAll('input[type=checkbox]')),status=f.querySelector('.pref-status');
    clearTimeout(status.timer);
    status.textContent='Saving…';
    do{
      var body=new URLSearchParams(new FormData(f)),saved=false;
      try{
        var r=await fetch(f.action,{method:'POST',body:body,redirect:'error',headers:{'X-Autosave':'1'}});
        saved=r.status===204;
      }catch(err){}
      if(saved)boxes.forEach(function(x){x.defaultChecked=body.has(x.name)});
    }while(boxes.some(function(x){return x.checked!==body.has(x.name)}));
    f.removeAttribute('aria-busy');
    if(!saved){
      boxes.forEach(function(x){
        x.checked=x.defaultChecked;
        if(x.hasAttribute('data-dark'))root.classList.toggle('dark',x.checked);
      });
      status.textContent='';
      toast('Settings couldn’t be saved. Try again.',true);
    }else{
      status.textContent='Saved';
      status.timer=setTimeout(function(){status.textContent=''},1600);
    }
  }
  d.addEventListener('change',function(e){
    var f=e.target.form;
    if(!f||!f.hasAttribute('data-autosave'))return;
    if(e.target.hasAttribute('data-dark'))root.classList.toggle('dark',e.target.checked);
    if(f.requestSubmit)f.requestSubmit();else f.querySelector('button[type=submit]').click();
  });
  d.addEventListener('submit',function(e){
    if(e.defaultPrevented||!window.fetch||!e.target.matches('.email-prefs[data-autosave]'))return;
    e.preventDefault();saveSwitches(e.target);
  });

  // My Membership: a To do button (Sign, Add) opens its form, folded away
  // below, and goes to it; so does opening the page at its #address. (On the
  // home page's card the forms aren't there: the card's script opens the
  // page at that address.)
  function openAt(id){
    var t=id&&d.getElementById(id);
    if(t&&t.tagName==='DETAILS'){t.open=true;t.scrollIntoView({block:'start'})}
  }
  // Back from a form with a mistake: its message is under the form, so go
  // to it once the page has loaded and the browser has gone to the #address
  // (on a phone the waiver text alone fills the screen).
  function toMistake(){
    var p=[].filter.call(d.querySelectorAll('details.mm-form[open] .msg.err'),function(p){return p.textContent.trim()})[0];
    if(p)p.scrollIntoView({block:'center'});
  }
  d.addEventListener('click',function(e){
    var a=e.target.closest&&e.target.closest('a[data-open]'),id=a&&a.hash.slice(1);
    if(!id||a.closest('.mm')||!d.getElementById(id))return;
    e.preventDefault();openAt(id);history.replaceState(null,'','#'+id);
  });
  if(location.hash)openAt(location.hash.slice(1));
  if(d.readyState==='complete')toMistake();else addEventListener('load',toMistake);

  // Dues may show a retry button after a partial cancellation. Always
  // render the server's outcome, never assume a subscription was stopped.
  inPlace('#dues form',async function(f){
    var page=await postPage(f);
    if(!page.querySelector('#dues [role=status],#dues [role=alert]'))throw new Error('Couldn’t confirm auto-renew. Check your membership.');
    swap(page,'#dues');
  });
  inPlace('form[action="/membership/household#household"]',async function(f){
    var page=await postPage(f),msg=page.querySelector('#membership > .cal-msg');
    if(!msg)throw new Error('Couldn’t confirm this change. Check your membership.');
    toast(msg.textContent.trim());
    if(f.elements.do.value==='send')return;
    if(mm){
      page.querySelectorAll('#todo a[data-open],#household a[data-open]').forEach(function(a){a.href='/membership'+a.hash});
      var count=page.querySelector('#todo .mm-n'),due=mm.querySelector('.mm-due,.mm-ok');
      if(due){
        due.className=count?'mm-due':'mm-ok';
        due.textContent=count?count.textContent+' to do':'All set';
      }
    }else{
      var old=d.querySelector('#add-adult'),next=page.querySelector('#add-adult');
      if(!next)old?.remove();
      else if(!old)d.querySelector('#minor-sign').before(next);
      else if(f.elements.do.value==='add')old.replaceWith(next);
    }
    swap(page,'#household');
    swap(page,'#todo,.mm-allset');
    mmFit();
  });

  // The profile form leaves the ride, settings and other unfinished forms alone.
  inPlace('#details form[action="/membership#details"]',async function(f){
    var page=await postPage(f);
    if(!page.querySelector('#saved'))throw new Error('Couldn’t save your details. Check your sign-in.');
    var photo=d.querySelector('.mm-photo'),incoming=page.querySelector('.mm-photo');
    if(photo&&incoming)incoming.replaceWith(photo);
    var account=swap(page,'#account');
    swap(page,'#todo,.mm-allset');
    account.querySelectorAll('input[type=tel][pattern]').forEach(phoneFormat);
    account.querySelector('[data-open]')?.focus({preventScroll:true});
    if(location.hash==='#details')history.replaceState(null,'',location.pathname+location.search+'#account');
  });
  inPlace('#settings form[action="/unsubscribe"],#settings form[action^="/membership/emails"]:not([data-autosave])',async function(f){
    var emails=d.querySelector('#settings .mm-switches dd'),off=f.matches('[action="/unsubscribe"]');
    if(emails.querySelector('[aria-busy]'))throw new Error('Please wait for settings to save.');
    var page=await postPage(f);
    if(off){
      var back=page.querySelector('.form-card form[action^="/membership/emails"]');
      if(!back)throw new Error('Couldn’t update emails. Check your sign-in.');
      emails.replaceChildren('Off',back);
      f.remove();
      back.querySelector('button').focus({preventScroll:true});
    }else{
      var prefs=page.querySelector('.email-prefs[data-autosave]:not(#look)'),unsub=page.querySelector('#settings form[action="/unsubscribe"]');
      if(!prefs||!unsub||!page.querySelector('#emails'))throw new Error('Couldn’t update emails. Check your sign-in.');
      emails.replaceChildren(prefs);
      d.querySelector('#settings .mm-acts').prepend(unsub);
      prefs.querySelector('input[type=checkbox]').focus({preventScroll:true});
    }
    d.querySelector('#settings .cal-msg')?.remove();
    toast(off?'Club emails are off.':page.querySelector('#emails').textContent.trim());
  });

  async function updatePhoto(f,body){
    var page=await postPage(f,body);
    if(!page.querySelector('#account .cal-msg'))throw new Error('Couldn’t update your photo.');
    var face=d.querySelector('.mm-bar .mm-face'),fresh=page.querySelector('.mm-bar .mm-face');
    if(face.matches('label'))face.replaceWith(fresh);
    else face.replaceChildren(fresh.querySelector('img')||page.querySelector('.mm-photo .mm-face').textContent);
    var photo=swap(page,'.mm-photo');
    myPhoto(photo.querySelector('form[data-photo]'));
    d.querySelectorAll('#account > .cal-msg,#account > .msg.err').forEach(function(m){m.remove()});
    toast(page.querySelector('#account .cal-msg').textContent);
  }
  inPlace('.mm-photo form:not([data-photo])',function(f){return updatePhoto(f,new FormData(f))});

  // My Membership's photo: picking one opens a round crop (drag to move,
  // slider to zoom), and Save sends that square as a JPG. Without scripts
  // the picked file goes as it is, and the server takes its middle square.
  var myPhoto=function(f){ // also for the home page's My Membership card (below)
    var file=f.querySelector('input[type=file]'),send=f.querySelector('.photo-send');
    if(!file||!window.FormData||!HTMLCanvasElement.prototype.toBlob)return;
    if(send)send.hidden=true;
    file.addEventListener('change',function(){
      var pick=file.files&&file.files[0];if(!pick)return;
      var url=URL.createObjectURL(pick),img=new Image();
      img.onerror=function(){URL.revokeObjectURL(url);file.value='';toast('Choose a JPG or PNG photo.',true)};
      img.onload=function(){sheet(img,url)};
      img.src=url;
    });
    function sheet(img,url){
      var S=280,OUT=480,zoom=1,x=0,y=0,drag=null;
      var dlg=d.createElement('dialog');dlg.className='photo-sheet';dlg.setAttribute('aria-label','My photo');
      dlg.innerHTML='<h2>My photo</h2><div class="photo-crop"><canvas width="'+S*2+'" height="'+S*2+'"></canvas></div>'+
        '<label class="photo-zoom">Zoom <input type="range" min="1" max="4" step="0.01" value="1"></label>'+
        '<p class="msg err" role="alert" hidden></p>'+
        '<div class="photo-btns"><button type="button" class="btn btn-quiet photo-cancel">Cancel</button><button type="button" class="btn photo-save">Save</button></div>';
      d.body.appendChild(dlg);
      var c=dlg.querySelector('canvas'),ctx=c.getContext('2d'),range=dlg.querySelector('input'),err=dlg.querySelector('.msg');
      var base=Math.max(S/img.naturalWidth,S/img.naturalHeight); // fills the circle at zoom 1
      function clamp(){
        var w=img.naturalWidth*base*zoom,h=img.naturalHeight*base*zoom;
        x=Math.min(0,Math.max(S-w,x));y=Math.min(0,Math.max(S-h,y));
      }
      function draw(to,side){
        var k=side/S,g=to.getContext('2d');
        g.fillStyle='#fff';g.fillRect(0,0,side,side);
        g.drawImage(img,x*k,y*k,img.naturalWidth*base*zoom*k,img.naturalHeight*base*zoom*k);
      }
      function show(){clamp();draw(c,S*2)}
      x=(S-img.naturalWidth*base)/2;y=(S-img.naturalHeight*base)/2;show();
      range.addEventListener('input',function(){
        var z=+range.value,cx=S/2-x,cy=S/2-y; // zoom about the middle
        x=S/2-cx*z/zoom;y=S/2-cy*z/zoom;zoom=z;show();
      });
      c.addEventListener('pointerdown',function(e){e.preventDefault();drag=[e.clientX,e.clientY,x,y];try{c.setPointerCapture(e.pointerId)}catch(er){}});
      c.addEventListener('pointermove',function(e){
        if(!drag)return;
        var k=S/c.getBoundingClientRect().width;
        x=drag[2]+(e.clientX-drag[0])*k;y=drag[3]+(e.clientY-drag[1])*k;show();
      });
      function stop(){drag=null}
      c.addEventListener('pointerup',stop);c.addEventListener('pointercancel',stop);
      function close(){dlg.close();dlg.remove();URL.revokeObjectURL(url);file.value=''}
      dlg.querySelector('.photo-cancel').addEventListener('click',close);
      dlg.addEventListener('cancel',function(e){e.preventDefault();close()});
      var save=dlg.querySelector('.photo-save');
      save.addEventListener('click',function(){
        save.disabled=true;
        var o=d.createElement('canvas');o.width=o.height=OUT;draw(o,OUT);
        o.toBlob(function(b){
          var fd=new FormData();fd.append('t',f.querySelector('[name=t]').value);fd.append('photo',b,'photo.jpg');
          updatePhoto(f,fd).then(close)
            .catch(function(e){save.disabled=false;err.hidden=false;err.textContent=e instanceof TypeError?'That didn’t save. Try again.':e.message});
        },'image/jpeg',.9);
      });
      dlg.showModal();
    }
  };
  d.querySelectorAll('form[data-photo]').forEach(myPhoto);

  // A link to a closed section (like "Update" on the membership page) opens it.
  d.addEventListener('click',function(e){
    var a=e.target.closest&&e.target.closest('a[href^="#"]'),t=a&&a.getAttribute('href').length>1&&d.getElementById(a.getAttribute('href').slice(1));
    if(t&&t.tagName==='DETAILS')t.open=true;
  });

  // Membership page opened from the button in the confirm email: press
  // Confirm for them, once the page is really shown (not while it's being
  // prerendered). The server never confirms on a plain page load, since email
  // scanners open links too.
  // The pay page (data-auto="Opening checkout…") goes on to Stripe the same way.
  var auto=d.querySelector('form[data-auto]');
  if(auto){
    var b=auto.querySelector('button'),was=b&&b.lastChild.textContent;
    var go=function(){if(b){b.disabled=true;b.lastChild.textContent=auto.dataset.auto||'Confirming…'}auto.submit()};
    if(d.prerendering)d.addEventListener('prerenderingchange',go,{once:true});else go();
    // Back from Stripe with the browser's Back button: the button works again
    addEventListener('pageshow',function(e){if(e.persisted&&b){b.disabled=false;b.lastChild.textContent=was}});
  }

  // Join form: write phone numbers as 301-555-0123 while they're typed. One
  // from another country, typed with its + code, stays as it's typed.
  d.querySelectorAll('form.join input[type=tel][pattern]').forEach(phoneFormat);
  function phoneFormat(el){
    function fmt(){
      if(/^\s*\+(?!\s*1)/.test(el.value))return;
      // Count the digits before the cursor, so it can go back after the same
      // digit once the dashes move (otherwise it jumps to the end)
      var before=el.value.slice(0,el.selectionStart).replace(/\D/g,'').length;
      var n=el.value.replace(/\D/g,'');
      if(n[0]==='1'){n=n.slice(1);before=Math.max(0,before-1)} // no US area code starts with 1, so it's the country code
      n=n.slice(0,10);
      el.value=n.length>6?n.slice(0,3)+'-'+n.slice(3,6)+'-'+n.slice(6):n.length>3?n.slice(0,3)+'-'+n.slice(3):n;
      if(d.activeElement!==el)return;
      var at=0;
      for(var k=0;at<el.value.length&&k<before;at++)if(el.value[at]!=='-')k++;
      el.setSelectionRange(at,at);
    }
    el.addEventListener('input',fmt);
    if(el.value)fmt();
  }

  // Join form: the signature's printed name follows the first and last name
  // typed above, until it's changed by hand
  (function(){
    var f=d.querySelector('form.join[action="/join"]');
    if(!f)return;
    var first=f.querySelector('input[name=first]'),last=f.querySelector('input[name=last]'),sig=f.querySelector('input[name=signature]');
    if(!first||!last||!sig)return;
    var full=function(){return (first.value.trim()+' '+last.value.trim()).trim()};
    var follow=!sig.value||sig.value===full();
    var copy=function(){if(follow)sig.value=full()};
    first.addEventListener('input',copy);last.addEventListener('input',copy);
    sig.addEventListener('input',function(){follow=sig.value===''||sig.value===full()});
  })();

  // Join and newsletter forms: the form token goes in once someone focuses,
  // taps or types in the form (noScript in public.go), so bots posting the
  // page's fields get nowhere.
  d.querySelectorAll('input[name=ft][data-ft]').forEach(function(ft){
    var arm=function(){ft.value=ft.getAttribute('data-ft')};
    ['focusin','pointerdown','keydown','input'].forEach(function(t){ft.form.addEventListener(t,arm)});
  });

  // Join form: submit in the background and swap in the result
  var form=d.querySelector('form.join[action="/join"]');
  if(form&&window.fetch)form.addEventListener('submit',function(e){
    e.preventDefault();
    var btn=form.querySelector('button[type=submit]'),msg=form.querySelector('.msg');
    function fail(text){msg.textContent=text;msg.classList.add('err');btn.disabled=false}
    btn.disabled=true;msg.textContent='';msg.classList.remove('err');
    fetch(form.action,{method:'POST',body:new URLSearchParams(new FormData(form)),headers:{Accept:'application/json'}})
      .then(function(r){return r.json()})
      .then(function(j){
        if(!j.ok)return fail(j.message);
        var done=d.querySelector('.joined'),pay=done.querySelector('.joined-pay');
        done.querySelector('.joined-title').textContent=j.message;
        done.querySelector('.joined-detail').textContent=j.detail||'';
        var link=done.querySelector('.joined-minors input[name=email]');if(link)link.value=form.querySelector('input[name=email]').value;
        if(j.pay_url){var a=pay.querySelector('a');a.href=j.pay_url;a.querySelector('span').textContent=j.pay_label;pay.hidden=false}else{pay.hidden=true}
        form.hidden=true;done.hidden=false;done.focus();
        d.querySelectorAll('.join-back,.join-foot').forEach(function(p){p.hidden=true}); // "Already a member?" no longer fits
        if(j.go&&j.pay_url){var a2=pay.querySelector('a');a2.removeAttribute('target');location.assign(j.pay_url)} // card payments: straight on to pay, back to a welcome
      })
      .catch(function(){fail('Couldn’t reach the server. Check your connection and try again.')});
  });

  // Share your photos: photos can be picked (more than once) or dropped on the
  // box, and show as tiles with a × and a caption box. Sending shrinks each
  // one on the phone first (a 5 MB photo becomes about half a megabyte), then
  // sends them together, filling each tile as its part goes up. A photo the
  // browser can't read goes as it is; the server checks everything again.
  var share=d.querySelector('form.share');
  if(share&&window.FormData&&window.XMLHttpRequest&&window.URL&&URL.createObjectURL)(function(){
    var input=share.querySelector('input[type=file]'),drop=share.querySelector('.share-drop'),list=share.querySelector('.share-previews'),
      btn=share.querySelector('button[type=submit]'),msg=share.querySelector('.msg'),count=share.querySelector('.share-count'),
      bar=share.querySelector('.share-progress'),album=share.querySelector('.share-album'),named=share.querySelector('.share-new'),
      hint=count.textContent,MAX=+input.getAttribute('data-max')||30,SIDE=2000,chosen=[],busy=false;
    input.required=false;
    function fail(text){msg.textContent=text;msg.classList.add('err');btn.disabled=busy=false;bar.hidden=true}
    function counted(){
      var n=chosen.length;list.hidden=!n;
      count.textContent=n?n+(n===1?' photo':' photos')+(n>MAX?' (up to '+MAX+')':''):hint;
    }
    function add(files){
      [].forEach.call(files,function(f){
        if(!/^image\//.test(f.type)&&!/\.(jpe?g|png|webp|gif|heic)$/i.test(f.name))return;
        var li=d.createElement('li'),img=d.createElement('img'),x=d.createElement('button'),cap=d.createElement('input'),fill=d.createElement('span'),
          item={file:f,li:li,cap:cap,fill:fill};
        img.alt='';img.src=URL.createObjectURL(f);img.onerror=function(){li.classList.add('noprev');li.setAttribute('data-name',f.name)};
        x.type='button';x.className='share-x';x.textContent='×';x.setAttribute('aria-label','Take out '+f.name);
        x.addEventListener('click',function(){if(busy)return;chosen.splice(chosen.indexOf(item),1);URL.revokeObjectURL(img.src);li.remove();counted()});
        cap.type='text';cap.maxLength=200;cap.placeholder='Caption (optional)';cap.setAttribute('aria-label','Caption for '+f.name);
        fill.className='share-fill';
        li.appendChild(img);li.appendChild(x);li.appendChild(cap);li.appendChild(fill);list.appendChild(li);chosen.push(item);
      });
      counted();msg.textContent='';msg.classList.remove('err');
    }
    input.addEventListener('change',function(){add(input.files);input.value=''});
    ['dragenter','dragover'].forEach(function(t){drop.addEventListener(t,function(e){e.preventDefault();drop.classList.add('over')})});
    ['dragleave','drop'].forEach(function(t){drop.addEventListener(t,function(){drop.classList.remove('over')})});
    drop.addEventListener('drop',function(e){e.preventDefault();if(!busy&&e.dataTransfer)add(e.dataTransfer.files)});
    // "Something else…" asks for the new album's name
    function showNew(){named.hidden=album.value!=='new'}
    if(album&&named){album.addEventListener('change',function(){showNew();if(!named.hidden)named.querySelector('input').focus()});showNew()}
    function shrink(file){return shrinkPhoto(file,SIDE)} // photos.js
    share.addEventListener('submit',function(e){
      e.preventDefault();
      if(busy)return;
      if(!chosen.length){fail('Add at least one photo.');input.focus();return}
      if(chosen.length>MAX)return fail('You can share up to '+MAX+' photos at a time.');
      busy=btn.disabled=true;msg.classList.remove('err');
      var out=[],i=0;
      (function next(){
        if(i<chosen.length){msg.textContent='Getting your photos ready… '+(i+1)+' of '+chosen.length;shrink(chosen[i].file).then(function(f){out.push(f);i++;next()});return}
        send(out);
      })();
    });
    function send(files){
      var fd=new FormData(share),ends=[],sum=0;
      fd.delete('photos');
      files.forEach(function(f,k){fd.append('photos',f,f.name);fd.append('caption',chosen[k].cap.value);sum+=f.size;ends.push(sum)});
      var x=new XMLHttpRequest();x.open('POST',share.action);x.setRequestHeader('Accept','application/json');
      bar.hidden=false;
      x.upload.onprogress=function(e){
        if(!e.lengthComputable)return;
        var k=e.loaded/e.total,at=k*sum;
        bar.firstChild.style.width=Math.round(k*100)+'%';msg.textContent='Sending… '+Math.round(k*100)+'%';
        chosen.forEach(function(it,j){var from=j?ends[j-1]:0;it.fill.style.width=Math.max(0,Math.min(1,(at-from)/(ends[j]-from)))*100+'%';it.li.classList.toggle('sent',at>=ends[j])});
      };
      x.onload=function(){
        var j=null;try{j=JSON.parse(x.responseText)}catch(err){}
        if(!j)return fail(x.status===413?'Those photos are too big to send together. Try a few at a time.':'Something went wrong. Try again in a minute.');
        if(!j.ok)return fail(j.message);
        var done=d.querySelector('.share-done'),see=done.querySelector('.share-see');done.querySelector('.joined-detail').textContent=j.detail||'';
        if(j.link){see.href=j.link;see.textContent='See them'}
        share.hidden=true;done.hidden=false;done.focus();
      };
      x.onerror=function(){fail('Couldn’t reach the server. Check your connection and try again.')};
      x.send(fd);
    }
  })();

  // Photo albums: "Load more" adds the next page of photos without leaving
  // the page. A photo opens full screen over the page, with arrows (and the
  // arrow keys, or a swipe) to step through the album, its caption and
  // credit, and buttons to share a link to it or download it. While it's
  // open the address bar shows the photo's own page, so that link works too.
  // Without JavaScript, or a browser without <dialog>, each photo opens on
  // its own page.
  var grid=d.querySelector('.gal'),more=d.querySelector('.gal-more a');
  function loadMore(){
    if(!more||!window.fetch||!window.DOMParser)return Promise.resolve(false);
    more.textContent='Loading…';
    return fetch(more.href).then(function(r){return r.text()}).then(function(t){
      var doc=new DOMParser().parseFromString(t,'text/html');
      [].forEach.call(doc.querySelectorAll('.gal>li'),function(li){grid.appendChild(d.importNode(li,true))});
      var nx=doc.querySelector('.gal-more a');
      if(nx){more.href=nx.getAttribute('href');more.textContent='Load more photos'}else{more.parentNode.remove();more=null}
      return true;
    }).catch(function(){if(more)more.textContent='Load more photos';return false});
  }
  if(grid&&more&&window.fetch)more.addEventListener('click',function(e){e.preventDefault();loadMore()});
  var view=d.querySelector('.gal-view');
  if(grid&&view&&view.showModal)(function(){
    var img=view.querySelector('img'),cap=view.querySelector('.gal-view-cap'),by=view.querySelector('.gal-view-by'),n=view.querySelector('.gal-view-n'),
      dl=view.querySelector('.gal-view-dl'),shareBtn=view.querySelector('.gal-view-share'),total=+grid.getAttribute('data-total'),albumURL=location.href,at=0,x0=null,y0=null;
    function links(){return [].slice.call(grid.querySelectorAll('li>a'))}
    function load(el,a){
      var ss=a.getAttribute('data-srcset');
      el.removeAttribute('srcset');if(ss){el.sizes='100vw';el.srcset=ss}
      el.src=a.getAttribute('data-full');
    }
    function show(i){
      var ls=links();at=(i+ls.length)%ls.length;var a=ls[at];
      load(img,a);img.alt=a.querySelector('img').alt;
      cap.textContent=a.getAttribute('data-caption');by.textContent='Photo by '+a.getAttribute('data-by');
      n.textContent=(at+1)+' of '+total;
      dl.href=a.getAttribute('data-full');dl.setAttribute('download',a.getAttribute('data-download'));
      shareBtn.textContent='Share';
      if(history.replaceState)history.replaceState(null,'',a.href);
      var nx=ls[at+1];if(nx)load(new Image(),nx); // starts loading the next one, so stepping feels instant
    }
    function step(by){
      var ls=links();
      if(by>0&&at===ls.length-1&&more)loadMore().then(function(){show(at+1)});
      else show(at+by);
    }
    grid.addEventListener('click',function(e){
      var a=e.target.closest('li>a');
      if(!a||e.metaKey||e.ctrlKey||e.shiftKey)return;
      e.preventDefault();show(links().indexOf(a));view.showModal();
    });
    view.querySelector('.gal-view-x').addEventListener('click',function(){view.close()});
    view.querySelector('.gal-view-prev').addEventListener('click',function(){step(-1)});
    view.querySelector('.gal-view-next').addEventListener('click',function(){step(1)});
    view.addEventListener('click',function(e){if(e.target===view||e.target.tagName==='FIGURE')view.close()});
    view.addEventListener('keydown',function(e){if(e.key==='ArrowLeft')step(-1);else if(e.key==='ArrowRight')step(1)});
    view.addEventListener('close',function(){if(history.replaceState)history.replaceState(null,'',albumURL);var a=links()[at];if(a)a.focus()});
    view.addEventListener('touchstart',function(e){x0=e.touches[0].clientX;y0=e.touches[0].clientY},{passive:true});
    view.addEventListener('touchend',function(e){
      if(x0===null)return;var dx=e.changedTouches[0].clientX-x0,dy=e.changedTouches[0].clientY-y0;x0=null;
      if(Math.abs(dx)>50&&Math.abs(dx)>Math.abs(dy))step(dx<0?1:-1);
      else if(dy>90&&Math.abs(dy)>Math.abs(dx)*2)view.close(); // a swipe down closes it
    });
    shareBtn.addEventListener('click',function(){
      var url=links()[at].href;
      if(navigator.share)navigator.share({title:d.title,url:url}).catch(function(){});
      else if(navigator.clipboard)navigator.clipboard.writeText(url).then(function(){shareBtn.textContent='Link copied'});
      else prompt('Copy this link',url);
    });
    if(total<2)[].forEach.call(view.querySelectorAll('.gal-view-prev,.gal-view-next'),function(b){b.hidden=true});
  })();
  // A survey's pictures (survey.html): Full size opens the picture over the
  // page, like the gallery, with a close button, arrows (or a swipe) to the
  // question's other pictures, and Pick this one. Tapping outside it, Esc,
  // the back gesture or a swipe down closes it. Without <dialog> the link
  // opens the picture on its own.
  var sview=d.querySelector('.survey-view');
  if(sview&&sview.showModal)(function(){
    var img=sview.querySelector('img'),cap=sview.querySelector('.gal-view-cap'),n=sview.querySelector('.gal-view-n'),pick=sview.querySelector('.survey-view-pick'),list=[],at=0,x0=null,y0=null;
    function radio(a){var l=a.closest('label');return l&&l.querySelector('input')}
    function show(i){
      at=(i+list.length)%list.length;var a=list[at],r=radio(a);
      img.src=a.href;img.alt=a.getAttribute('data-label');cap.textContent=a.getAttribute('data-label');
      n.textContent=list.length>1?(at+1)+' of '+list.length:'';
      pick.textContent=r&&r.checked?'Picked':'Pick this one';pick.disabled=!r||r.checked;
      [].forEach.call(sview.querySelectorAll('.gal-view-prev,.gal-view-next'),function(b){b.hidden=list.length<2});
    }
    d.addEventListener('click',function(e){
      var a=e.target.closest&&e.target.closest('.survey-zoom');
      if(!a||e.metaKey||e.ctrlKey||e.shiftKey)return;
      e.preventDefault();list=[].slice.call(a.closest('fieldset').querySelectorAll('.survey-zoom'));show(list.indexOf(a));sview.showModal();
    });
    [].forEach.call(sview.querySelectorAll('.gal-view-x,.survey-view-close'),function(b){b.addEventListener('click',function(){sview.close()})});
    sview.querySelector('.gal-view-prev').addEventListener('click',function(){show(at-1)});
    sview.querySelector('.gal-view-next').addEventListener('click',function(){show(at+1)});
    pick.addEventListener('click',function(){var r=radio(list[at]);if(r){r.checked=true;r.dispatchEvent(new Event('change',{bubbles:true}))}sview.close()});
    sview.addEventListener('click',function(e){if(e.target===sview||e.target.tagName==='FIGURE')sview.close()});
    sview.addEventListener('keydown',function(e){if(e.key==='ArrowLeft')show(at-1);else if(e.key==='ArrowRight')show(at+1)});
    sview.addEventListener('close',function(){var a=list[at];if(a){var r=radio(a);(r&&r.checked?r:a).focus()}});
    sview.addEventListener('touchstart',function(e){x0=e.touches[0].clientX;y0=e.touches[0].clientY},{passive:true});
    sview.addEventListener('touchend',function(e){
      if(x0===null)return;var dx=e.changedTouches[0].clientX-x0,dy=e.changedTouches[0].clientY-y0;x0=null;
      if(Math.abs(dx)>50&&Math.abs(dx)>Math.abs(dy))show(at+(dx<0?1:-1));
      else if(dy>90&&Math.abs(dy)>Math.abs(dx)*2)sview.close();
    });
  })();
  // A photo's own page: the arrow keys step to the next and previous photos
  if(d.querySelector('.photo-page'))d.addEventListener('keydown',function(e){
    var a=d.querySelector(e.key==='ArrowLeft'?'.photo-nav [rel=prev]':e.key==='ArrowRight'?'.photo-nav [rel=next]':null);
    if(a)location.href=a.href;
  });

  // Counts this page view for the admin's Stats screen (stats.go): which page,
  // and which site the link that brought you here was on. No cookies, and
  // nothing about who you are. Pages without a canonical address (like "page
  // not found") don't count, and a page loaded ahead of a click counts only
  // once it's shown.
  (function(){
    var c=d.querySelector('link[rel=canonical]');
    if(!c||!navigator.sendBeacon)return;
    function count(){navigator.sendBeacon('/admin/count',JSON.stringify({p:c.getAttribute('href'),r:d.referrer}))}
    if(d.prerendering)d.addEventListener('prerenderingchange',count,{once:true});else count();
  })();

  // The app's service worker (sw.js, app.go): pages already opened still
  // show with no signal. The offline page's Try again reloads the page the
  // rider was after.
  if('serviceWorker' in navigator)navigator.serviceWorker.register('/sw.js').catch(function(){});

  // Ride alerts (push.go, alertmail.go): the bell button opens a panel.
  // Where the browser can do notifications (on an iPhone, once the site is
  // on the home screen): Notify this phone, then once on, the Ride changes
  // and Club news switches (/push/topics) and Turn off alerts. Everywhere:
  // an email box for cancellations (/alerts/subscribe, confirmed by email).
  (function(){
    var btns=[].slice.call(d.querySelectorAll('.push-btn'));
    if(!btns.length)return;
    var can='serviceWorker' in navigator&&'PushManager' in window&&'Notification' in window;
    var on=false,reg=null;
    function each(sel,f){[].slice.call(d.querySelectorAll(sel)).forEach(f)}
    function panel(b){return b.parentNode.querySelector('.push-panel')}
    function boxes(){return [].slice.call(d.querySelectorAll('.push-topics input'))}
    function close(){btns.forEach(function(b){panel(b).hidden=true;b.setAttribute('aria-expanded','false')})}
    function set(v){
      on=v;
      btns.forEach(function(b){b.setAttribute('aria-pressed',v?'true':'false');b.classList.toggle('is-on',v);b.querySelector('span').textContent=v?b.dataset.on:b.dataset.off});
      each('.push-topics',function(x){x.hidden=!v});
      each('.push-on',function(x){x.hidden=v||!can||Notification.permission==='denied'});
    }
    function show(t){boxes().forEach(function(x){x.checked=t.indexOf(x.value)>=0})}
    var confirmedTopics=['changes','news'];
    function key(s){s=s.replace(/-/g,'+').replace(/_/g,'/');while(s.length%4)s+='=';var r=atob(s),a=new Uint8Array(r.length);for(var i=0;i<r.length;i++)a[i]=r.charCodeAt(i);return a}
    function post(path,body){return fetch(path,{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(body)})}
    function busy(v){btns.forEach(function(x){x.disabled=v});each('.push-panel button,.push-panel input',function(x){x.disabled=v})}
    // The site no longer has this phone (a new key after a restore): turn
    // alerts off here too, so the button says what's true.
    function gone(s){return s.unsubscribe().catch(function(){}).then(function(){set(false)})}
    function topics(s,t){
      return post('/push/topics',t?{endpoint:s.endpoint,topics:t}:{endpoint:s.endpoint}).then(function(r){
        if(r.status===404)return gone(s).then(function(){throw 404});
        if(!r.ok)throw r.status;
        return r.json().then(function(j){confirmedTopics=j.topics||[];show(confirmedTopics)});
      });
    }
    set(false);
    btns.forEach(function(b){b.hidden=false;b.addEventListener('click',function(){
      var p=panel(b),open=p.hidden;close();
      if(!open)return;
      p.style.left='';p.style.right='';p.hidden=false;b.setAttribute('aria-expanded','true');
      var box=p.getBoundingClientRect();
      if(box.right>innerWidth-8){p.style.left='auto';p.style.right='0'}
      if(on&&reg)reg.pushManager.getSubscription().then(function(s){if(!s)return set(false);return topics(s)}).catch(function(){});
    })});
    // Email: the same answer for any address; the email's Confirm turns it on.
    each('.push-mail',function(m){
      var input=m.querySelector('input[type=email]'),msg=m.querySelector('.push-mail-msg');
      function send(){
        if(!input.value||!input.checkValidity()){msg.textContent='Enter your email.';input.focus();return}
        busy(true);msg.textContent='';
        post('/alerts/subscribe',{email:input.value,website:m.querySelector('[name=website]').value}).then(function(r){
          return r.ok?r.json().then(function(j){msg.textContent=j.ok;input.value=''}):r.text().then(function(t){msg.textContent=t.trim()});
        }).catch(function(){msg.textContent='No connection. Try again.'}).then(function(){busy(false)});
      }
      m.querySelector('.push-mail-send').addEventListener('click',send);
      input.addEventListener('keydown',function(e){if(e.key==='Enter'){e.preventDefault();send()}});
    });
    d.addEventListener('click',function(e){if(!e.target.closest('.push-wrap'))close()});
    d.addEventListener('keydown',function(e){if(e.key==='Escape')close()});
    if(!can)return;
    navigator.serviceWorker.ready.then(function(r){
      reg=r;
      reg.pushManager.getSubscription().then(function(s){set(!!s&&Notification.permission==='granted')});
      each('.push-on',function(o){o.addEventListener('click',function(){
        busy(true);
        fetch('/push/key').then(function(r){return r.json()}).then(function(k){
          return reg.pushManager.subscribe({userVisibleOnly:true,applicationServerKey:key(k.key)});
        }).then(function(s){
          return post('/push/subscribe',s.toJSON()).then(function(r){if(!r.ok){s.unsubscribe();throw r.status}confirmedTopics=['changes','news'];show(confirmedTopics);set(true)});
        }).catch(function(){set(false)}).then(function(){busy(false)});
      })});
      boxes().forEach(function(x){x.addEventListener('change',function(){
        var p=x.closest('.push-panel'),t=boxes().filter(function(y){return y.closest('.push-panel')===p&&y.checked}).map(function(y){return y.value});
        show(t);busy(true);
        reg.pushManager.getSubscription().then(function(s){if(!s)return set(false);return topics(s,t)})
          .catch(function(){show(confirmedTopics);toast('Couldn’t save alerts. Try again.',true)}).then(function(){busy(false)});
      })});
      each('.push-off',function(o){o.addEventListener('click',function(){
        busy(true);
        reg.pushManager.getSubscription().then(function(s){
          if(!s)return set(false);
          return s.unsubscribe().then(function(){post('/push/unsubscribe',{endpoint:s.endpoint});set(false)});
        }).catch(function(){}).then(function(){busy(false)});
      })});
    });
  })();
  d.querySelectorAll('[data-reload]').forEach(function(a){a.addEventListener('click',function(e){e.preventDefault();location.reload()})});

  // A short message at the top that slides away (Join ride, comments)
  var toast=function(text,bad){ // bad: a problem (a ! instead of the check)
    var previous=d.querySelector('.toast');
    if(previous)previous.remove();
    var t=d.createElement('div');
    t.className=bad?'toast bad':'toast';t.setAttribute('role',bad?'alert':'status');
    t.innerHTML='<svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="'+(bad?'M12 7v6M12 17h.01':'M20 6 9 17l-5-5')+'"/></svg>';
    t.appendChild(d.createTextNode(text));
    d.body.appendChild(t);
    requestAnimationFrame(function(){requestAnimationFrame(function(){t.classList.add('show')})});
    setTimeout(function(){t.classList.remove('show');setTimeout(function(){t.remove()},400)},3500);
  };
  // Comments (ridecomments): Ctrl/Cmd+Enter posts
  d.addEventListener('keydown',function(e){
    if(e.key!=='Enter'||!(e.ctrlKey||e.metaKey))return;
    var f=e.target.closest&&e.target.closest('.rc-form,.mr-cform');
    if(!f||e.target.tagName!=='TEXTAREA')return;
    e.preventDefault();
    if(f.requestSubmit)f.requestSubmit();else f.querySelector('button').click();
  });
  // The heart responds immediately. The server confirms the count without
  // sending other members' identities or reloading the ride.
  function paintLike(f,liked,count){
    var b=f.querySelector('button');
    f.elements.on.value=liked?'0':'1';
    b.setAttribute('aria-pressed',liked);
    b.title=liked?'Unlike':'Like';
    b.querySelector('span').textContent=count||'Like';
    f.querySelector('[role=status]').textContent=count+(count===1?' like':' likes');
  }
  function setCount(el,selector,n){
    if(!el)return;
    var badge=el.querySelector(selector);
    if(!n){if(badge)badge.remove();return}
    if(!badge){
      badge=d.createElement('span');
      if(selector[0]==='.')badge.className=selector.slice(1);
      el.appendChild(badge);
    }
    badge.textContent=n;
  }
  d.addEventListener('submit',async function(e){
    var f=e.target;
    if(e.defaultPrevented||!window.fetch||!f.matches('.rc-form,.mr-cform,.rc-del,.comment-like'))return;
    e.preventDefault();
    var thread=f.closest('#comments,#mr-comments'),like=f.matches('.comment-like');
    if(thread.hasAttribute('aria-busy')||f.hasAttribute('aria-busy'))return;
    var body=new URLSearchParams(new FormData(f)),editor=f.querySelector('textarea');
    var btn=f.querySelector('button'),busy=like?f:thread;
    if(editor&&!editor.value.trim()){editor.focus();toast('Type a comment.',true);return}
    busy.setAttribute('aria-busy','true');
    if(like){
      var was=body.get('on')==='0',count=parseInt(btn.querySelector('span').textContent,10)||0;
      btn.classList.toggle('just-liked',!was);
      paintLike(f,!was,count+(was?-1:1));
    }else btn.disabled=true;
    var problem;
    try{
      var r=await fetch(f.action,{method:'POST',body:body,headers:{Accept:'application/json'},redirect:'error'});
      var result=await r.json();
      if(!r.ok||result.error){problem=result.error;throw new Error(r.status)}
      if(like){
        paintLike(f,result.liked,result.count);
        return;
      }
      var card=thread.id==='mr-comments',list=thread.querySelector('ol');
      var temp=d.createElement('template');
      temp.innerHTML=result.html;
      var next=temp.content.querySelector('ol');
      // Preserve any heart that was already being saved when the post began.
      list.querySelectorAll('.comment-like[aria-busy]').forEach(function(pending){
        var match=Array.from(next.querySelectorAll('.comment-like')).find(function(x){return x.getAttribute('action')===pending.getAttribute('action')});
        if(match)match.replaceWith(pending);
      });
      list.replaceWith(next);
      thread.querySelectorAll('.cal-msg').forEach(function(el){el.remove()});
      setCount(thread.querySelector('h2,h3'),card?'.mm-n':'.rc-n',result.count);
      if(card){
        var ride=thread.closest('.mm-ride'),pill=ride.querySelector('.mr-cbtn');
        setCount(pill,'span',result.count);
        d.querySelectorAll('.ride-card .rc-link').forEach(function(link){
          if(link.pathname!=='/calendar/ride/'+ride.dataset.key)return;
          var foot=link.closest('.ride-card').querySelector('.rc-foot'),badge=foot.querySelector('.rc-count');
          if(!badge){badge=d.createElement('span');badge.className='rc-count';foot.appendChild(badge)}
          badge.replaceChildren(pill.querySelector('svg').cloneNode(true),String(result.count));
          badge.title=result.count+(result.count===1?' comment':' comments');
        });
        mmFit();mmPeek();
      }
      if(editor&&editor.value===body.get('text')){
        editor.value='';
        if(!card||!mm||mmIsOpen())f.scrollIntoView({block:'nearest'});
      }
      if(!editor&&d.activeElement===d.body)thread.querySelector('textarea')?.focus({preventScroll:true});
      toast(result.message);
    }catch(err){
      if(like){btn.classList.remove('just-liked');paintLike(f,was,count)}
      toast(problem||'Couldn’t update comments. Try again.',true);
    }finally{
      busy.removeAttribute('aria-busy');
      btn.disabled=false;
    }
  });
  // Join ride on the ride page. Swap the list and action bar in place.
  if(d.querySelector('.ride-page')&&window.fetch&&window.DOMParser){
    var phone=matchMedia('(max-width:1099px)'),scrim=null,opener=null;
    var setSheet=function(open){
      var f=d.getElementById('in-form');
      if(!f)open=false;
      root.classList.toggle('sheet-open',open);
      if(f){
        if(open){f.setAttribute('role','dialog');f.setAttribute('aria-modal','true')}else{f.removeAttribute('role');f.removeAttribute('aria-modal')}
      }
      if(open&&!scrim){scrim=d.createElement('div');scrim.className='in-scrim';scrim.addEventListener('click',function(){setSheet(false)});d.body.appendChild(scrim)}
      if(!open&&scrim){scrim.remove();scrim=null}
      if(open)setTimeout(function(){var i=f.querySelector('input[name=rider_name]');if(i)i.focus({preventScroll:true})},50);
      else if(opener&&d.contains(opener))opener.focus({preventScroll:true});
    };
    d.addEventListener('click',function(e){
      var a=e.target.closest('[data-sheet]');
      if(a&&phone.matches&&d.getElementById('in-form')){e.preventDefault();opener=a;setSheet(true);return}
      if(e.target.closest('.in-close'))setSheet(false);
    });
    d.addEventListener('keydown',function(e){if(e.key==='Escape'&&root.classList.contains('sheet-open'))setSheet(false)});
    phone.addEventListener('change',function(m){if(!m.matches)setSheet(false)});

    d.addEventListener('submit',function(e){
      var f=e.target;
      if(e.defaultPrevented||!(f.matches('.in-form')||f.matches('.out-form')))return;
      e.preventDefault();
      var btn=f.querySelector('[type=submit]');
      if(btn&&btn.disabled)return;
      if(btn)btn.disabled=true;
      fetch(f.action,{method:'POST',body:new URLSearchParams(new FormData(f)),credentials:'same-origin'})
        .then(function(r){if(!r.ok||r.url.indexOf('/calendar/ride/')<0)throw new Error(r.status);return r.text()})
        .then(function(html){
          var nd=new DOMParser().parseFromString(html,'text/html'),err=nd.querySelector('.cal-err');
          if(err){
            var p=f.querySelector('.in-err');
            if(!p){p=d.createElement('p');p.className='cal-msg cal-err in-err';p.setAttribute('role','alert');f.insertBefore(p,btn)}
            p.textContent=err.textContent;
            if(btn)btn.disabled=false;
            return;
          }
          setSheet(false);
          ['.going-act','.in-dock','.ride-going'].forEach(function(sel){
            var o=d.querySelector(sel),n=nd.querySelector(sel);
            if(o&&n)o.replaceWith(d.importNode(n,true));else if(o)o.remove();
          });
          var ok=nd.querySelector('.cal-msg:not(.cal-err)');
          if(ok)toast(ok.textContent);
        })
        .catch(function(){if(btn)btn.disabled=false;toast('Couldn’t update this ride. Try again.',true)});
    });
  }

  // My Membership card (membership.html "mm-card", nextride.go): the home
  // page is the same cached page for everyone, so a signed-in device asks for
  // its card here and slides it up from the bottom. × or Esc hides it on this
  // device until what it shows changes (pv_nr_closed = its data-key). Tapped,
  // it grows into the whole My Membership page and the address becomes
  // /membership; Back, Esc, the down arrow or the scrim shrink it again. The
  // card has none of the page's long forms: their buttons open the page.
  var mm=null,mmScrim=null,mmPushed=false,mmFrom='',mmTitle=d.title;
  var mmGet=function(q){
    return fetch('/calendar/next'+q,{credentials:'same-origin',cache:'no-store'}).then(function(r){
      if(r.status!==200)return null;
      return r.text().then(function(h){return new DOMParser().parseFromString(h,'text/html').querySelector('aside.mm')});
    });
  };
  var mmIsOpen=function(){return !!(mm&&mm.classList.contains('is-open'))};
  // the closed card's height: its top and the ride (site.css animates to and from it)
  var mmFit=function(){
    if(!mm||mmIsOpen())return;
    var b=mm.querySelector('.mm-bar'),r=mm.classList.contains('mm-min')?null:mm.querySelector('.mm-ride');
    root.style.setProperty('--mm-h',(b.offsetHeight+(r?r.offsetHeight:0)+2)+'px');
  };
  // Comments on the closed card: the sheet opens to just the ride
  // (.mm-ride-only, as tall as the ride and More: --mm-peek), the comments
  // lit up a moment; More, a tap on the title, or pulling on past the ride's
  // end shows the rest of My Membership.
  var mmRideOnly=function(){return !!(mm&&mm.classList.contains('mm-ride-only'))};
  var mmPeek=function(){
    if(!mmRideOnly())return;
    var r=mm.querySelector('.mm-rest')||mm.querySelector('.mm-ride');
    if(r)mm.style.setProperty('--mm-peek',Math.ceil(r.offsetTop+r.offsetHeight+parseFloat(getComputedStyle(r).marginBottom||0))+'px');
  };
  var mmAll=function(){
    if(!mmRideOnly())return;
    mm.classList.remove('mm-ride-only');
    var sc=mm.querySelector('.mm-scroll'),r=mm.querySelector('.mm-more');
    if(r)requestAnimationFrame(function(){sc.scrollTo({top:Math.max(sc.scrollTop,r.offsetTop-sc.clientHeight*.55),behavior:'smooth'})});
  };
  var mmFlash=function(s){
    s.classList.remove('mr-flash');void s.offsetWidth;s.classList.add('mr-flash');
    s.addEventListener('animationend',function(){s.classList.remove('mr-flash')},{once:true});
  };
  var mmBehind=function(on){[d.querySelector('.skip'),d.querySelector('.hdr'),d.getElementById('main'),d.querySelector('.ftr')].forEach(function(el){if(el)el.inert=on})};
  var mmOpen=function(to,push){
    if(!mm)return;
    var s=to&&mm.querySelector(to),was=mmIsOpen();
    if(!was){
      if(s)mm.classList.add('mm-ride-only');
      mm.classList.add('is-open');root.classList.add('mm-open');
      mm.setAttribute('role','dialog');mm.setAttribute('aria-modal','true');
      var t=mm.querySelector('.mm-tap');if(t)t.setAttribute('aria-expanded','true');
      mmBehind(true);
      if(push!==false&&location.pathname!=='/membership'){mmFrom=location.href;history.pushState({mm:1},'','/membership');mmPushed=true}
      d.title='My Membership — PaxVelo';
      var dn=mm.querySelector('.mm-down');if(dn)dn.focus({preventScroll:true});
      mmPeek();
    }
    // once it has grown (.45s): measured again at its open width, then the part asked for in view and lit
    if(s)setTimeout(function(){if(!mmIsOpen())return;mmPeek();s.scrollIntoView({block:'nearest',behavior:'smooth'});mmFlash(s)},was?0:460);
  };
  var mmClose=function(fromBack){
    if(!mmIsOpen())return;
    if(mmPushed&&!fromBack){history.back();return} // popstate shrinks it
    mmPushed=false;
    mm.classList.remove('is-open','mm-ride-only');root.classList.remove('mm-open');
    mm.removeAttribute('role');mm.removeAttribute('aria-modal');
    var t=mm.querySelector('.mm-tap');if(t)t.setAttribute('aria-expanded','false');
    mmBehind(false);
    mm.querySelector('.mm-scroll').scrollTop=0;
    d.title=mmTitle;
    mmFit();
    if(t)t.focus({preventScroll:true});
  };
  // × shrinks the card to its strip (photo, title, to-do count) until a new
  // ride or to-do changes its key; the strip still opens My Membership.
  var mmDismiss=function(){
    if(!mm)return;
    try{localStorage.setItem('pv_nr_closed',mm.getAttribute('data-key')||'')}catch(e){}
    if(mmIsOpen())mmClose(true);
    mm.classList.add('mm-min');mmFit();
    var t=mm.querySelector('.mm-tap');if(t)t.focus({preventScroll:true});
  };
  if(mark&&location.pathname==='/'&&window.fetch&&window.DOMParser&&!d.querySelector('.in-dock')){
    mmGet('').then(function(el){
      if(!el)return;
      var closed=null;
      try{closed=localStorage.getItem('pv_nr_closed')}catch(e){}
      if(closed!==null&&closed===el.getAttribute('data-key'))el.classList.add('mm-min');
      mmScrim=d.createElement('div');mmScrim.className='mm-scrim';d.body.appendChild(mmScrim);
      mm=d.importNode(el,true);d.body.appendChild(mm);
      mm.querySelectorAll('form[data-photo]').forEach(myPhoto);
      mmFit();
      requestAnimationFrame(function(){requestAnimationFrame(function(){if(mm)mm.classList.add('mm-show')})});
    }).catch(function(){});
    addEventListener('resize',function(){mmFit();mmPeek();heroDrop()});
    // The hero's words sit lifted above the card; once a scroll stops they
    // glide down by as much as the page moved (--hero-drop, site.css), so
    // they settle just above the card until they reach the photo's foot,
    // and what follows the hero comes right after them, not a dark gap.
    var heroIn=d.querySelector('.hero-in'),dropWait=0;
    var heroDrop=function(){
      if(!heroIn||!mm)return;
      var lift=mm.classList.contains('mm-show')?(parseFloat(root.style.getPropertyValue('--mm-h'))||0)+.75*parseFloat(getComputedStyle(root).fontSize):0;
      root.style.setProperty('--hero-drop',Math.max(0,Math.min(scrollY,lift))+'px');
    };
    if(heroIn)addEventListener('scroll',function(){clearTimeout(dropWait);dropWait=setTimeout(heroDrop,150)},{passive:true});
    addEventListener('popstate',function(){
      if(!mm)return;
      if(location.pathname==='/membership'){if(!mmIsOpen()){mmOpen(null,false);mmPushed=true}}
      else mmClose(true);
    });
    d.addEventListener('click',function(e){
      if(!mm)return;
      if(e.target===mmScrim){mmClose();return}
      if(!mm.contains(e.target)||e.defaultPrevented)return;
      var t=e.target;
      if(t.closest('.mm-x')){mmDismiss();return}
      if(t.closest('.mm-down')){mmClose();return}
      if(t.closest('.mm-rest')){mmAll();return}
      if(t.closest('.mm-tap')){if(mmRideOnly())mmAll();else if(mmIsOpen())mmClose();else mmOpen();return}
      var a=t.closest('a[href]');
      if(a&&/^#mr-/.test(a.getAttribute('href'))){e.preventDefault();mmOpen(a.getAttribute('href'));return} // Comments
      if(a&&a.pathname==='/membership'&&a.hash&&!e.ctrlKey&&!e.metaKey&&!e.shiftKey){ // a To do button: the page, at its form
        e.preventDefault();
        if(mmPushed)history.replaceState(null,'',mmFrom);
        location.assign(a.href);
        return;
      }
      if(!mmIsOpen()&&!t.closest('a,button,form,label,input,textarea'))mmOpen();
    });
    // Drag: up on the closed card grows it with the finger and opens it past
    // a short pull (or a flick); down on the open sheet's top (or its content
    // scrolled to the top) shrinks it again on phones. A drag swallows the
    // tap that would follow it.
    var drag=null,dragEnd=0;
    d.addEventListener('touchstart',function(e){
      if(!mm||e.touches.length!==1||!mm.contains(e.target)||e.target.closest('input,textarea,select,.mm-x'))return;
      var open=mmIsOpen(),sc=mm.querySelector('.mm-scroll');
      if(open&&(innerWidth>=768||(!e.target.closest('.mm-bar')&&sc.scrollTop>0)))return;
      drag={y:e.touches[0].clientY,x:e.touches[0].clientX,t:Date.now(),h:mm.offsetHeight,open:open,on:false,dy:0};
    },{passive:true});
    d.addEventListener('touchmove',function(e){
      if(!drag||!mm)return;
      var dy=e.touches[0].clientY-drag.y,dx=e.touches[0].clientX-drag.x;
      if(!drag.on){
        if(Math.abs(dy)<8||Math.abs(dx)>Math.abs(dy)||(drag.open?dy<0:dy>0)){if(Math.abs(dy)>=8||Math.abs(dx)>=8)drag=null;return}
        drag.on=true;mm.style.transition='none';mm.classList.add('mm-drag');
      }
      e.preventDefault();drag.dy=dy;
      var now=Date.now();drag.v=(drag.ly!==undefined&&now>drag.lt)?(e.touches[0].clientY-drag.ly)/(now-drag.lt):0;drag.ly=e.touches[0].clientY;drag.lt=now;
      if(drag.open)mm.style.transform='translateY('+Math.max(0,dy)+'px)';
      else mm.style.height=Math.min(innerHeight-44,drag.h-dy)+'px';
    },{passive:false});
    var mmToPage=function(){
      if(mmPushed)history.replaceState(null,'',mmFrom);
      var go=function(){location.assign('/membership')};
      if(matchMedia('(prefers-reduced-motion: reduce)').matches){go();return}
      mm.style.height='';mm.classList.add('mm-go');root.classList.add('mm-going');
      setTimeout(go,260);
    };
    addEventListener('pageshow',function(e){if(e.persisted&&mm){mm.classList.remove('mm-go');root.classList.remove('mm-going');mmFit()}}); // back from the page
    var dragDone=function(){
      if(!drag)return;
      var g=drag;drag=null;
      if(!g.on||!mm)return;
      dragEnd=Date.now();
      var fast=Math.abs(g.dy)/Math.max(1,dragEnd-g.t)>.5;
      mm.style.transition='';mm.classList.remove('mm-drag');void mm.offsetHeight;
      if(g.open){mm.style.transform='';if(g.dy>100||(fast&&g.dy>30))mmClose()}
      else{
        // all the way up, or a quick flick: the card becomes the My Membership page
        var top=g.h-g.dy>=innerHeight-44-24,flick=g.v<-.9&&-g.dy>40;
        if(top||flick){mmToPage();return}
        mm.style.height='';if(-g.dy>70||(fast&&-g.dy>25))mmOpen()
      }
    };
    // Just the ride (mmRideOnly): pulling up 40px more once its end is in
    // view, or scrolling on with a wheel, shows the rest.
    var more=null,wheel=0,atEnd=function(sc){return sc.scrollTop+sc.clientHeight>=sc.scrollHeight-2};
    d.addEventListener('touchstart',function(e){more=mmRideOnly()&&e.touches.length===1&&mm.contains(e.target)?{y:null}:null},{passive:true});
    d.addEventListener('touchmove',function(e){
      if(!more||!mmRideOnly())return;
      var y=e.touches[0].clientY;
      if(!atEnd(mm.querySelector('.mm-scroll'))){more.y=null;return}
      if(more.y===null||y>more.y)more.y=y;
      else if(more.y-y>40){more=null;mmAll()}
    },{passive:true});
    d.addEventListener('wheel',function(e){
      if(!mmRideOnly()||!mm.contains(e.target)||e.deltaY<=0||!atEnd(mm.querySelector('.mm-scroll'))){wheel=0;return}
      wheel+=e.deltaY;if(wheel>150){wheel=0;mmAll()}
    },{passive:true});
    d.addEventListener('touchend',dragDone);
    d.addEventListener('touchcancel',dragDone);
    d.addEventListener('click',function(e){if(Date.now()-dragEnd<400&&mm&&mm.contains(e.target)){e.preventDefault();e.stopPropagation()}},true);
    // Capture: runs before the menu's Esc, so an Esc that shuts the menu or
    // Info leaves the card alone, and one in the photo crop only shuts that.
    d.addEventListener('keydown',function(e){
      if(e.key!=='Escape'||!mm||(e.target.closest&&e.target.closest('dialog')))return;
      if(mmIsOpen()){e.stopPropagation();mmClose();return}
      if(!root.classList.contains('menu-open')&&!(dd&&dd.classList.contains('open')))mmDismiss();
    },true);
  }
  // Update all copies of this ride together. Only the attendance row
  // changes on the membership card, keeping the map and comment draft.
  var joining=new Set();
  async function changeAttendance(url,body,key,on){
    if(joining.has(key))return;
    joining.add(key);
    var ride=d.querySelector('.mm-ride'),problem;
    if(ride&&ride.dataset.key!==key)ride=null;
    if(ride)body.set('foot','1');
    var buttons=Array.from(d.querySelectorAll('.rc-in')).filter(function(b){return b.dataset.key===key});
    if(ride)buttons.push(ride.querySelector('.mr-foot'));
    buttons.forEach(function(b){b.setAttribute('aria-busy','true')});
    try{
      var r=await fetch(url,{method:'POST',body:body,headers:{Accept:'application/json'}});
      if(!r.ok||r.redirected){
        var err=new DOMParser().parseFromString(await r.text(),'text/html').querySelector('.cal-err');
        if(err)problem=err.textContent.trim();
        throw new Error(r.status);
      }
      var result=await r.json();
      if(mine){
        var i=mine.in.indexOf(key);
        if(on){if(i>=0)mine.in.splice(i,1)}else if(i<0)mine.in.push(key);
      }
      d.querySelectorAll('.rc-in').forEach(function(x){
        if(x.dataset.key!==key)return;
        rcSet(x,!on);rcCount(x.closest('.ride-card'),result.count);
      });
      if(ride){
        if(!result.foot){toast('Ride updated. Check the ride page for the latest list.');return}
        var old=ride.querySelector('.mr-foot'),comments=old.querySelector('.mr-cbtn');
        var focus=old.contains(d.activeElement);
        var temp=d.createElement('template');
        temp.innerHTML=result.foot;
        var foot=temp.content.querySelector('.mr-foot');
        if(comments&&foot.querySelector('.mr-cbtn'))foot.querySelector('.mr-cbtn').replaceWith(comments);
        ride.classList.toggle('is-in',!on);
        old.replaceWith(foot);
        if(focus)foot.querySelector('button,a.mr-waiver')?.focus({preventScroll:true});
        mmFit();mmPeek();
      }
      toast(on?'Got it. You\u2019re off the list.':'You\u2019re in. See you there!');
    }catch(err){toast(problem||'Couldn’t update this ride. Try again.',true)}
    finally{
      buttons.forEach(function(b){b.removeAttribute('aria-busy')});
      joining.delete(key);
    }
  }
  d.addEventListener('submit',function(e){
    var f=e.target;
    if(e.defaultPrevented||!f.matches('.mr-join,.mr-out')||!window.fetch)return;
    e.preventDefault();
    changeAttendance(f.action,new URLSearchParams(new FormData(f)),f.closest('.mm-ride').dataset.key,f.matches('.mr-out'));
  });

  // Send to Garmin (garmin.go), on the ride page and the My Membership card:
  // sent without leaving the page, the answer as a toast; signed out or not
  // connected yet, it goes on to Sign in or to Garmin (and the course goes
  // once they're back).
  d.addEventListener('submit',function(e){
    var f=e.target;
    if(e.defaultPrevented||!f.matches||!f.matches('form.garmin-send')||!window.fetch)return;
    e.preventDefault();
    var b=f.querySelector('button');
    if(b){if(b.disabled)return;b.disabled=true}
    fetch(f.action,{method:'POST',credentials:'same-origin',headers:{'Accept':'application/json'}})
      .then(function(r){return r.json()})
      .then(function(a){
        if(a.go){location.assign(a.go);return}
        if(b)b.disabled=false;
        toast(a.msg,!!a.err);
      })
      .catch(function(){if(b)b.disabled=false;toast('That didn\u2019t go through. Try again.',true)});
  });

  // Join ride on ride cards (cardin.go): Next Rides, Coming up and the
  // calendar's pop-up cards are the same page for everyone. A signed-in
  // device, or one that has joined a ride before (its pv_rider cookie can't be
  // read here, so pv_rode remembers it), asks /calendar/mine once which rides
  // it's on and those buttons turn green. Signed in, a tap sends Join ride or
  // Can't make it without leaving the page; any other tap (signed out, a
  // ride asking for the waiver, before the answer) opens the ride's form.
  var mine=null;
  function rcWaiver(b){return !!(mine&&mine.waiver&&mine.waiver.indexOf(b.getAttribute('data-key'))>=0)}
  function rcSet(b,on){
    b.classList.toggle('is-in',on);
    var t=b.querySelector('span');if(t)t.textContent=on?'You\u2019re in':'Join ride';
    if(mine&&mine.signed&&!rcWaiver(b)){
      b.setAttribute('role','button');b.setAttribute('aria-pressed',on?'true':'false');
      if(on)b.title='Can\u2019t make it';else b.removeAttribute('title');
    }
  }
  function rcPaint(){
    if(!mine)return;
    d.querySelectorAll('.rc-in').forEach(function(b){rcSet(b,mine.in.indexOf(b.getAttribute('data-key'))>=0)});
  }
  // the card's "N going", when it counts ride joins (not an event's RSVP)
  function rcCount(card,n){
    var g=card&&card.querySelector('.rc-going[data-in]'),t=g&&g.lastChild;
    if(!t||t.nodeType!==3)return;
    t.nodeValue=n+' going';g.hidden=!n;
  }
  var rode=function(v){try{if(v===undefined)return localStorage.getItem('pv_rode')==='1';if(v)localStorage.setItem('pv_rode','1');else localStorage.removeItem('pv_rode')}catch(e){}return false};
  if(d.querySelector('.out-form'))rode(true); // the ride page with this device on it
  if(d.querySelector('.rc-in')&&window.fetch&&(mark||rode())){
    fetch('/calendar/mine',{credentials:'same-origin',cache:'no-store'})
      .then(function(r){if(!r.ok)throw new Error(r.status);return r.json()})
      .then(function(j){
        if(!j||!Array.isArray(j.in))return;
        mine=j;rode(j.in.length>0);
        rcPaint();
      }).catch(function(){});
    d.addEventListener('click',function(e){
      var b=e.target.closest&&e.target.closest('.rc-in');
      if(!b||e.defaultPrevented||!mine||!mine.signed||!mine.ft||rcWaiver(b)||e.button||e.ctrlKey||e.metaKey||e.shiftKey||e.altKey)return;
      e.preventDefault();
      if(b.getAttribute('aria-busy'))return; // already sending
      var key=b.getAttribute('data-key')||'',on=b.classList.contains('is-in');
      changeAttendance('/calendar/ride/'+encodeURIComponent(key)+(on?'/out':'/in'),new URLSearchParams({ft:mine.ft,website:''}),key,on);
    });
    // a link acting as a button: Space presses it too
    d.addEventListener('keydown',function(e){
      if(e.key===' '&&e.target.matches&&e.target.matches('.rc-in[role=button]')){e.preventDefault();e.target.click()}
    });
  }
  // The card is one link (its name, stretched over it: site.css); a tap on a
  // part that keeps its own tooltip (weather, comments) goes there too.
  d.addEventListener('click',function(e){
    var c=e.target.closest&&e.target.closest('.ride-card');
    if(!c||e.defaultPrevented||e.target.closest('a,button'))return;
    var l=c.querySelector('.rc-link'),sel=window.getSelection&&getSelection();
    if(l&&!(sel&&String(sel)))l.click();
  });
})();
