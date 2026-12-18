'use strict';

// Both host platforms publish four-byte length-prefixed NAL units. WebCodecs
// accepts Annex B without a description. Prefix SPS/PPS only for sync frames.
function annexB(bytes,sets) {
  const parts=[],view=new DataView(bytes.buffer,bytes.byteOffset,bytes.byteLength);
  let size=0;
  const add=part=>{if(!part.length||parts.length>=2048)throw Error();parts.push(part);size+=4+part.length;};
  for(const set of sets)add(set);
  for(let i=0;i<bytes.length;){
    const n=view.getUint32(i);i+=4;
    if(!n||i+n>bytes.length)throw Error();
    add(bytes.subarray(i,i+n));i+=n;
  }
  const data=new Uint8Array(size);
  let offset=0;
  for(const part of parts){
    data[offset+3]=1;offset+=4;
    data.set(part,offset);offset+=part.length;
  }
  return data;
}

// Relative to the fitted picture. Keep the focus in source coordinates so
// a resize, a decoder resolution change or a tab switch cannot move a click.
class LocalViewport {
  static levels=[1,1.25,1.5,2,3,4];
  constructor(){this.reset();}
  reset(){this.level=0;this.x=this.y=0.5;}
  get scale(){return LocalViewport.levels[this.level];}
  zoom(level,x=this.x,y=this.y){
    const before=this.scale;
    this.level=Math.max(0,Math.min(level,LocalViewport.levels.length-1));
    this.x=x+(this.x-x)*before/this.scale;
    this.y=y+(this.y-y)*before/this.scale;
  }
  layout(w,h,iw,ih){
    const k=this.scale*Math.min(w/iw,h/ih),width=k*iw,height=k*ih;
    const bound=(c,edge)=>edge>=0.5?0.5:Math.min(1-edge,Math.max(edge,c));
    this.x=bound(this.x,w/(2*width));
    this.y=bound(this.y,h/(2*height));
    return {left:w/2-width*this.x,top:h/2-height*this.y,width,height};
  }
}

// Only use existing per-session telemetry. Missing echoes are not zero RTT,
// and a static desktop must not be diagnosed as a bad network by its FPS.
class SessionTrend {
  samples=[];
  add({rtt,fps,kbps,elapsedSec,receivedBytes},time){
    if(![rtt,fps,kbps].every(Number.isSafeInteger)||rtt< -1||fps<0||kbps<0)return false;
    this.samples.push({rtt,fps,kbps,time,elapsedSec,receivedBytes});
    while(this.samples.length>64||time-this.samples[0].time>=60000)this.samples.shift();
    return true;
  }
  snapshot(now){
    const last=this.samples.at(-1);
    if(!last||now-last.time>=4000)return null;
    const series=this.samples.filter(s=>now-s.time<60000);
    const recent=series.slice(-5).filter(s=>now-s.time<8000);
    const valid=recent.filter(s=>s.rtt>=0).map(s=>s.rtt);
    let state='采样中',warning=false;
    if(recent.length>=4){
      if(recent.length-valid.length>=3)state='回报不足';
      else if(valid.filter(n=>n>=150).length>=3)state='延迟偏高';
      else if(valid.length>=4)state=Math.max(...valid)-Math.min(...valid)>=100?'延迟波动':'延迟平稳';
      warning=state!=='采样中'&&state!=='延迟平稳';
    }
    const times=series.map(s=>s.rtt).filter(n=>n>=0).sort((a,b)=>a-b);
    const avg=k=>Math.round(series.reduce((n,s)=>n+s[k],0)/series.length);
    return {series,last,state,warning,recent:recent.length,high:times.filter(ms=>ms>=150).length,
      valid:times.length,p95:times[Math.ceil(times.length*.95)-1],
      ceiling:Math.max(100,Math.ceil((times.at(-1)||0)/50)*50),fps:avg('fps'),kbps:avg('kbps')};
  }
}

function usageLabel({elapsedSec:sec,receivedBytes:bytes}={}){
  if(![sec,bytes].every(n=>Number.isSafeInteger(n)&&n>=0))return '';
  const time=[Math.floor(sec/3600),Math.floor(sec/60)%60,sec%60].map(n=>String(n).padStart(2,'0')).join(':');
  const units=['B','KB','MB','GB','TB'];
  let index=0;
  while(bytes>=1000&&index<units.length-1){bytes/=1000;index++;}
  return '本次连接 '+time+' · 已接收 '+bytes.toFixed(index?2:0)+' '+units[index];
}

class TrendPanel {
  constructor(find,release){
    this.button=find('.stats');
    this.panel=find('.trend');
    this.panel.querySelector('button').onclick=()=>this.panel.close();
    this.button.onclick=()=>{
      release();
      this.panel.showModal();
      this.render();
    };
    this.reset();
  }
  reset(){
    clearTimeout(this.expiry);
    this.series=new SessionTrend();
    if(this.panel.open)this.panel.close();
    this.button.hidden=true;
    this.button.textContent='';
  }
  update(sample){
    if(!this.series.add(sample,performance.now()))return;
    clearTimeout(this.expiry);
    this.expiry=setTimeout(()=>this.render(),4001);
    this.button.hidden=false;
    this.render();
  }
  render(){
    const s=this.series.snapshot(performance.now());
    const speed=n=>n>=1000?(n/1000).toFixed(2)+' Mbps':n+' kbps';
    const text=!s?'暂无新采样':(s.warning?s.state+' · ':'')+(s.last.rtt<0?'—':s.last.rtt+' ms')+
        ' · '+s.last.fps+' FPS · ↓ '+speed(s.last.kbps);
    this.button.textContent=text;
    this.button.setAttribute('aria-label','网络详情：'+text);
    this.button.toggleAttribute('data-warning',!!s?.warning);
    if(!this.panel.open)return;
    const el=selector=>this.panel.querySelector(selector);
    el('strong').textContent=s?'近 '+s.recent+' 次 · '+s.state:'暂无新采样';
    el('strong').toggleAttribute('data-warning',!!s?.warning);
    el('.scale').textContent=s?'操作往返 · 0–'+s.ceiling+' ms':'等待下一次回报';
    el('.sample-count').textContent=s?'最近 60 秒 · 有效 '+s.valid+' / '+s.series.length+' 次 · ≥150 ms：'+s.high+' 次':'';
    el('.p95').textContent=s?.p95==null?'—':s.p95+' ms';
    el('.avg-fps').textContent=s?s.fps+' FPS':'—';
    el('.avg-speed').textContent=s?speed(s.kbps):'—';
    const usage=el('.usage');
    usage.textContent=usageLabel(s?.last);
    usage.hidden=!usage.textContent;
    let previous,path='';
    for(const point of s?.series||[]){
      if(point.rtt<0){previous=null;continue;}
      const x=300-296*(s.last.time-point.time)/60000,y=66-60*point.rtt/s.ceiling;
      path+=(previous&&point.time-previous.time<=2500?'L':'M')+x.toFixed(1)+' '+y.toFixed(1)+'l0 0 ';
      previous=point;
    }
    el('path').setAttribute('d',path.trim());
  }
}

// Filter the existing list locally. A refresh invalidates the old options;
// a click that was already in progress must never choose a replacement.
class SourcePicker {
  constructor(find,options,release,choose){
    this.panel=find('.source-picker');
    this.button=find('.find-source');
    const panel=this.panel,query=panel.querySelector('input'),kind=panel.querySelector('select');
    const list=panel.querySelector('.source-list'),summary=panel.querySelector('small');
    const filter=()=>{
      const term=query.value.trim().toLocaleLowerCase();
      const rows=[];
      for(const option of options.options){
        const type=option.value==='$main-display'||option.value.startsWith('$display-')?'display':'window';
        const label=option.textContent;
        if(kind.value&&type!==kind.value||!label.toLocaleLowerCase().includes(term))continue;
        const row=document.createElement('button');
        row.textContent=(type==='display'?'显示器':'窗口')+' · '+label;
        if(option.selected){row.setAttribute('aria-current','true');row.textContent='当前 · '+row.textContent;}
        row.onclick=()=>{
          if(!panel.open||!list.contains(row)||options.disabled||option.parentElement!==options)return;
          panel.close();
          options.value=option.value;
          choose(option.value);
        };
        rows.push(row);
      }
      list.replaceChildren(...rows);
      list.scrollTop=0;
      summary.textContent=rows.length?'找到 '+rows.length+' 项，点击切换':'没有匹配的画面';
    };
    panel.querySelector('button').onclick=()=>panel.close();
    panel.onclose=()=>{if(!panel.open){query.value=kind.value='';list.replaceChildren();}};
    query.oninput=kind.onchange=filter;
    this.button.onclick=()=>{
      if(options.disabled)return;
      release();
      query.value=kind.value='';
      filter();
      panel.showModal();
    };
  }
}

class Viewer {
  constructor(root,request,done){
    this.root=root;
    this.done=done;
    this.find=selector=>root.querySelector(selector);
    this.canvas=this.find('canvas');
    this.paint=this.canvas.getContext('2d',{alpha:false});
    this.stage=this.find('.stage');
    this.msg=this.find('.stage p');
    this.targets=this.find('.targets');
    this.warn=this.find('.viewer-status span');
    this.transport=this.find('.transport');
    this.source='$main-display';
    this.generation=0;
    this.clock=0;
    this.frames=new Map();
    this.targets.onchange=()=>this.select(this.targets.value);
    this.find('.reload').onclick=()=>{
      this.send('list','spark-desktop/2');
      if(this.targets.value===this.source)this.select(this.source);
    };
    this.find('.end').onclick=()=>this.close();
    this.bindViewport();
    this.tune=this.find('.tune');
    this.quality=this.find('.quality');
    this.tune.onclick=()=>{
      this.quality.hidden=!this.quality.hidden;
      this.tune.setAttribute('aria-expanded',String(!this.quality.hidden));
    };
    const form=this.quality.elements;
    const presets=this.quality.querySelectorAll('.presets button');
    const reflectPreset=()=>{
      for(const button of presets){
        const selected=Object.entries(button.dataset).every(([key,value])=>form[key].value===value);
        button.setAttribute('aria-pressed',String(selected));
      }
    };
    for(const button of presets)button.onclick=()=>{
      for(const [key,value] of Object.entries(button.dataset))form[key].value=value;
      reflectPreset();
    };
    this.quality.onchange=reflectPreset;
    reflectPreset();
    this.quality.onsubmit=e=>{
      e.preventDefault();
      this.preferences={type:'tune',quality:form.quality.value,edge:Number(form.edge.value),fps:Number(form.fps.value),codec:form.codec.value};
      this.send('tune',JSON.stringify(this.preferences));
    };
    this.sound=this.find('.sound');
    this.sound.onclick=async()=>{
      if(this.audio){this.stopAudio();return;}
      try{
        const audio=this.audio=new AudioContext({latencyHint:'interactive'});
        await audio.resume();
        if(audio!==this.audio)return;
        this.nextSound=0;
        this.sound.textContent='停止收听';
        this.send('sound',JSON.stringify({type:'sound',enabled:true}));
      }catch{this.stopAudio(false);this.warn.textContent='无法启动本机音频播放。';}
    };
    this.clip=this.find('.clip');
    this.clip.onclick=()=>{
      const enable=!this.syncing;
      if(enable&&!confirm('仅在本次连接中同步双方新复制的文本，可能包含敏感内容。是否开启？'))return;
      this.send('clip',enable?'on':'off');
    };
    this.bindInput();
    this.editor=this.find('.tab-editor');
    this.picker=new SourcePicker(this.find,this.targets,this.releaseKeys,id=>this.select(id));
    this.trend=new TrendPanel(this.find,this.releaseKeys);
    const url=new URL('viewer',location.href);
    url.protocol='ws:';
    const ws=this.ws=new WebSocket(url);
    ws.binaryType='arraybuffer';
    ws.onopen=()=>{ws.send(JSON.stringify(request));request=null;};
    ws.onmessage=event=>{
      if(this.closed)return;
      try{
        if(typeof event.data==='string')this.event(JSON.parse(event.data));
        else this.frame(event.data);
      }catch{this.recover();}
    };
    ws.onclose=()=>this.close('连接已关闭。请确认服务和登录状态，再重新配对。');
  }
  send(kind,body=''){
    if(this.closed||this.ws.readyState!==WebSocket.OPEN)return false;
    this.ws.send(JSON.stringify({kind,body}));
    return true;
  }
  clear(message){
    this.releaseKeys?.();
    this.generation++;
    this.info=this.down=null;
    this.updateInput();
    this.msg.textContent=message;
    this.msg.hidden=false;
    this.canvas.hidden=true;
    this.canvas.width=1;
    this.transport.textContent='';
    this.trend.reset();
    this.picker.panel.close();
    this.cancelPresentation();
    this.frames.clear();
    if(this.decoder&&this.decoder.state!=='closed')this.decoder.close();
    this.decoder=null;
    clearTimeout(this.watchdog);
  }
  close(reason=''){
    if(this.closed)return;
    this.editor.close();
    this.setFocus(false);
    this.releaseKeys();
    this.stopAudio();
    window.removeEventListener('blur',this.releaseKeys);
    this.closed=true;
    this.files?.dispose();
    this.resize.disconnect();
    this.clear('');
    this.ws.close();
    this.root.remove();
    this.done(reason);
  }
  background(hidden){
    if(hidden){
      this.editor.close();
      this.picker.panel.close();
      this.find('.type-text input').value='';
      this.setFocus(false);
      this.releaseKeys();
      this.stopAudio();
      if(this.syncing)this.send('clip','off');
      this.setClipboard(false);
      if(!this.canSuspend)this.trend.reset();
      if(this.online&&this.canSuspend&&!this.suspended){
        this.suspended=true;
        this.clear('已暂停');
        this.send('suspend');
      }
    }else if(this.online&&this.suspended){
      this.suspended=false;this.resuming=true;
      this.send('list','spark-desktop/2');
    }
    this.backgrounded=hidden;
  }
  select(id){
    const option=this.targets.selectedOptions[0];
    if(!option||option.value!==id)return;
    this.chooseRequired=false;
    const identity=option.sourceKey;
    if(this.source!==id||this.identity!==identity){
      this.viewport.reset();
      this.find('.type-text input').value='';
    }
    this.identity=identity;
    if(this.backgrounded&&this.canSuspend){this.source=id;return;}
    this.clear('正在请求画面…');
    this.source=id;
    this.failures=0;
    this.warn.textContent='';
    this.send('select',id);
  }
  event({kind,body}){
    if(kind==='pending')this.clear(body);
    else if(kind==='connected'){
      this.online=true;
      this.canSuspend=this.suspended=false;
      this.resuming=true;
      this.clear('连接成功，正在获取画面列表…');
      this.send('list','spark-desktop/2');
    }else if(kind==='stats'){
      if(this.online&&this.info&&!this.backgrounded&&!this.suspended)this.trend.update(JSON.parse(body));
    }else if(kind==='aux'){
      this.aux(JSON.parse(body));
    }else if(kind==='offline'){
      this.setFocus(false);
      this.files?.dispose();this.files=null;
      this.tune.hidden=this.quality.hidden=true;
      this.stopAudio(false);
      this.sound.hidden=true;
      this.clip.hidden=true;
      this.setClipboard(false);
      this.online=false;
      this.targets.disabled=this.find('.reload').disabled=true;
      this.picker.button.hidden=true;
      this.find('.type-text input').value='';
      this.clear(body);
    }else if(kind==='ended')this.close(body);
    else if(kind==='problem')this.clear(body);
    else if(kind==='receipt'){
      const {reason}=JSON.parse(body);
      if(reason)this.warn.textContent=reason;
    }else if(kind==='targets'){
      this.picker.panel.close();
      const indexes=new Map();
      const add=(id,app,title)=>{
        if(typeof id!=='string'||!id||indexes.has(id))return;
        const label=[app,title].filter(Boolean).join(' · ')||'未命名窗口';
        const option=new Option(label,id);
        option.sourceKey=JSON.stringify([app,title]);
        indexes.set(id,option);
      };
      add('$main-display',this.virtual?'虚拟显示器':'主显示器','');
      for(const t of JSON.parse(body)||[])if(t)add(t.id,t.app,t.title);
      this.targets.replaceChildren(...indexes.values());
      this.picker.button.hidden=indexes.size<2;
      this.targets.disabled=this.find('.reload').disabled=false;
      // Never silently switch to sharing the full display when a specific
      // window vanished while the transport was reconnecting.
      this.targets.value=this.source;
      if(this.chooseRequired||!indexes.has(this.source)||(this.identity&&this.identity!==indexes.get(this.source).sourceKey)){
        this.chooseRequired=true;
        this.find('.type-text input').value='';
        this.targets.selectedIndex=-1;
        this.clear('原画面已关闭或变更，请重新选择。');
      }
      else if(this.resuming)this.select(this.source);
      this.resuming=false;
    }
  }
  stopAudio(notify=true){
    if(!this.audio)return;
    this.audio.close().catch(()=>{});
    this.audio=null;
    this.sound.textContent='收听声音';
    if(notify)this.send('sound',JSON.stringify({type:'sound',enabled:false}));
  }
  playAudio(data){
    const ctx=this.audio;
    if(!ctx||ctx.state!=='running'||typeof data!=='string'||data.length>900)return;
    if(this.nextSound-ctx.currentTime>0.18)return;
    let bytes;
    try{bytes=atob(data);}catch{return;}
    if(bytes.length!==640)return;
    const buffer=ctx.createBuffer(1,640,16000),pcm=buffer.getChannelData(0);
    for(let i=0;i<640;i++){
      const u=255^bytes.charCodeAt(i);
      const value=(((u&15)*8+132)<<((u>>4)&7))-132;
      pcm[i]=(u&128?-value:value)/32768;
    }
    const source=ctx.createBufferSource();
    source.buffer=buffer;source.connect(ctx.destination);
    const when=Math.max(ctx.currentTime+0.025,this.nextSound);
    source.start(when);this.nextSound=when+0.04;
  }
  setClipboard(enabled){
    this.syncing=enabled;
    this.clip.textContent=enabled?'停止同步剪贴板':'开启剪贴板';
  }
  aux(msg){
    if(msg.type==='hello'){
      this.virtual=!!msg.virtual;
      if(msg.readOnly&&!this.readOnly)this.releaseKeys();
      this.readOnly=!!msg.readOnly;
      this.updateInput();
      this.canSuspend=!!msg.suspend;
      if(this.backgrounded)this.background(true);
      this.sound.hidden=!msg.sound;
      this.tune.hidden=!msg.tune;
      if(msg.tune&&this.preferences)this.send('tune',JSON.stringify(this.preferences));
      this.physical=msg.keyboard==='physical';
      this.clip.hidden=!msg.clipboard;
      this.setClipboard(false);
    }else if(msg.type==='sound'){
      if(!msg.enabled)this.stopAudio(false);
      if(msg.revoked)this.sound.hidden=true;
      if(msg.error)this.warn.textContent=msg.error;
    }else if(msg.type==='audio'){
      this.playAudio(msg.data);
    }else if(msg.type==='tuned'){
      this.quality.hidden=true;
      this.tune.setAttribute('aria-expanded','false');
      if(this.targets.value===this.source)this.select(this.source);
    }else if(msg.type==='share'){
      this.files?.dispose();
      this.files=msg.files?new Transfer(this.root,msg=>this.send('file',JSON.stringify(msg))):null;
    }else if(msg.type==='file'){
      this.files?.receive(msg);
    }else if(msg.type==='clipState'){
      this.setClipboard(!!msg.enabled);
      if(msg.revoked)this.clip.hidden=true;
    }
  }
  recover(){
    if(this.closed||!this.online)return;
    if(++this.failures>3){
      if(!this.tune.hidden&&this.quality.elements.codec.value!=='jpeg'){
        this.quality.elements.codec.value='jpeg';
        this.quality.requestSubmit();
        return;
      }
      this.clear('无法解码，请升级 WebView2 或切换画面。');return;
    }
    this.clear('正在恢复画面…');
    this.send('refresh');
  }
  cancelPresentation(){
    if(this.boundary!=null)cancelAnimationFrame(this.boundary);
    this.boundary=null;
    clearTimeout(this.drainTimer);
    this.staged?.picture.close();
    this.staged=null;
  }
  drainPicture(){
    const staged=this.staged;
    this.staged=null;
    this.cancelPresentation();
    if(!staged)return;
    try{this.present(staged.picture,staged.item);}
    catch{this.recover();}
    finally{staged.picture.close();}
  }
  // Don't overwrite an unpainted picture just because two TCP messages
  // arrived in one display interval. Only a decoded surface may wait; never
  // drop an encoded reference. Bound the hold on slow/hidden displays.
  present(picture,item){
    if(this.closed||this.generation!==item.generation)return;
    if(item.direct||document.hidden||!picture.clone){
      this.cancelPresentation();
      this.draw(picture,item);
      return;
    }
    if(this.boundary!=null){
      if(this.staged){
        this.send('seen',this.staged.item.meta.id);
        this.staged.picture.close();
      }else{
        this.drainTimer=setTimeout(()=>this.drainPicture(),3);
      }
      this.staged={picture:picture.clone(),item};
      return;
    }
    this.draw(picture,item);
    this.boundary=requestAnimationFrame(()=>{
      if(!this.staged){this.boundary=null;return;}
      clearTimeout(this.drainTimer);
      this.drainTimer=setTimeout(()=>this.drainPicture(),0);
    });
  }
  draw(picture,item){
    const {meta,direct,id,generation}=item;
    if(this.closed||this.generation!==generation)return;
    if(id>this.lastDrawn||!this.lastDrawn){
      const w=picture.displayWidth||picture.width,h=picture.displayHeight||picture.height;
      if(!w||!h||w>8192||h>8192||w*h>24000000)throw Error();
      const resize=this.canvas.width!==w||this.canvas.height!==h;
      const first=!this.info;
      if(resize){this.canvas.width=w;this.canvas.height=h;}
      this.paint.drawImage(picture,0,0,w,h);
      this.send('shown',meta.id);
      this.lastDrawn=id;
      this.info=meta;
      this.failures=0;
      this.msg.hidden=true;
      this.canvas.hidden=false;
      if(first||resize)this.placePicture();
      if(first)this.updateViewControls();
      const label=[direct?'P2P 直连':'中转',w+' × '+h,meta.codec==='avc'?'H.264':'JPEG'].join(' · ');
      if(this.transport.textContent!==label)this.transport.textContent=label;
    }else this.send('seen',meta.id);
  }
  frame(buffer){
    const header=new DataView(buffer),len=header.getUint32(1);
    if(len>16384||buffer.byteLength<=5+len)throw Error();
    const meta=JSON.parse(new TextDecoder().decode(new Uint8Array(buffer,5,len)));
    if(!this.online||this.suspended||this.resuming||this.chooseRequired||this.failures>3||meta.source!==this.source){
      this.send('seen',meta.id);return;
    }
    const generation=this.generation;
    const item={meta,direct:header.getUint8(0)===1,id:++this.clock,generation};
    const bytes=new Uint8Array(buffer,5+len);
    const bad=()=>{
      if(this.generation!==generation)return;
      if(meta.codec==='avc')this.software=true;
      this.recover();
    };
    if(meta.codec==='jpeg'){
      createImageBitmap(new Blob([bytes],{type:'image/jpeg'})).then(bitmap=>{
        try{this.draw(bitmap,item);}finally{bitmap.close();}
      }).catch(bad);
      return;
    }
    const sets=(meta.avcParameterSets||[]).map(b=>Uint8Array.from(atob(b),c=>c.charCodeAt(0)));
    if(sets.length){
      const codec='avc1.'+Array.from(sets[0].slice(1,4),n=>n.toString(16).padStart(2,'0')).join('');
      const signature=meta.avcParameterSets.join(',');
      if(!this.decoder||this.signature!==signature){
        if(this.decoder){
          this.decoder.close();
          this.frames.clear();
          clearTimeout(this.watchdog);
        }
        this.signature=signature;
        this.decoder=new VideoDecoder({
          output:picture=>{
            try{
              const pending=this.frames.get(picture.timestamp);
              this.frames.delete(picture.timestamp);
              if(!this.frames.size)clearTimeout(this.watchdog);
              if(pending)this.present(picture,pending);
            }catch{bad();}finally{picture.close();}
          },
          error:bad
        });
        this.decoder.configure({codec,optimizeForLatency:true,
          hardwareAcceleration:this.software?'prefer-software':'no-preference'});
      }
    }
    if(!this.decoder||this.frames.size>=16)throw Error();
    if(!this.frames.size)this.watchdog=setTimeout(bad,this.software?2500:1200);
    this.frames.set(item.id,item);
    this.decoder.decode(new EncodedVideoChunk({type:sets.length?'key':'delta',timestamp:item.id,data:annexB(bytes,sets)}));
  }
  setFocus(enabled){
    if(this.focused===enabled||enabled&&(!this.online||this.backgrounded||this.root.hidden))return;
    this.releaseKeys();
    this.focused=enabled;
    $('desktop').toggleAttribute('data-focus',enabled);
    const button=this.find('.focus-view');
    button.setAttribute('aria-pressed',String(enabled));
    button.textContent=enabled?'还原':'专注';
    this.placePicture();
  }
  bindViewport(){
    this.focused=false;
    this.find('.focus-view').onclick=()=>this.setFocus(!this.focused);
    this.viewport=new LocalViewport();
    const screen=this.find('.screen'),full=this.find('.full');
    full.onclick=async()=>{
      try{
        if(document.fullscreenElement)await document.exitFullscreen();
        else await screen.requestFullscreen();
        this.canvas.focus({preventScroll:true});
      }catch{this.warn.textContent='当前环境无法切换全屏。';}
    };
    screen.onfullscreenchange=()=>{full.textContent=document.fullscreenElement===screen?'退出全屏':'全屏';};
    this.find('.zoom-in').onclick=()=>this.setZoom(this.viewport.level+1);
    this.find('.zoom-out').onclick=()=>this.setZoom(this.viewport.level-1);
    this.find('.zoom-reset').onclick=()=>this.setZoom(0);
    this.resize=new ResizeObserver(()=>{this.cancelPointer();this.placePicture();});
    this.resize.observe(this.stage);
  }
  setZoom(level,x,y){
    if(!this.info)return;
    this.cancelPointer();
    this.viewport.zoom(level,x,y);
    this.placePicture();
    this.updateViewControls();
  }
  placePicture(){
    if(!this.info)return;
    const stage=this.stage.getBoundingClientRect();
    if(!stage.width||!stage.height)return;
    const c=this.canvas;
    const box=this.viewport.layout(stage.width,stage.height,c.width,c.height);
    c.style.width=box.width+'px';c.style.height=box.height+'px';
    c.style.transform='translate('+box.left+'px,'+box.top+'px)';
  }
  updateViewControls(){
    const {level,scale}=this.viewport,local=this.readOnly||this.inputPaused;
    this.find('.zoom-in').disabled=!this.info||level===LocalViewport.levels.length-1;
    this.find('.zoom-out').disabled=this.find('.zoom-reset').disabled=!this.info||level===0;
    this.find('.zoom-reset').textContent=level?scale+'× · 还原':'适应';
    this.canvas.classList.toggle('can-pan',local&&level>0);
    const hint=this.find('.view-hint');
    hint.textContent=hint.title=!this.info?'':local?'滚轮缩放 · 拖动平移':level?'按住中键平移，或暂停键鼠后拖动':'仅缩放本地画面';
  }
  cancelPointer(){
    this.down=this.pan=null;
    this.canvas.classList.remove('panning');
  }
  get canInput(){
    return this.info&&this.online&&!this.closed&&!this.suspended&&!this.backgrounded&&
      !this.inputPaused&&!this.readOnly&&!this.editor.open&&!this.picker.panel.open&&
      !this.trend.panel.open&&!this.root.hidden&&!$('control').hidden;
  }
  updateInput(){
    const locked=this.readOnly||this.inputPaused;
    const toggle=this.find('.pause-input'),state=this.find('.input-state');
    this.find('.focus-view').hidden=!this.online;
    toggle.hidden=!this.online||this.readOnly;
    toggle.textContent=this.inputPaused?'恢复键鼠':'暂停键鼠';
    toggle.setAttribute('aria-pressed',String(this.inputPaused));
    this.updateViewControls();
    this.find('.keys').hidden=locked;
    state.hidden=!this.online||!locked;
    state.textContent=this.readOnly?'仅查看':this.inputPaused?'键鼠已暂停':'';
    this.canvas.setAttribute('aria-label',locked?'远程画面，'+state.textContent:'远程画面，点击后可操作键鼠');
    if(locked){
      this.find('.keyboard').hidden=true;
      this.find('.keys').setAttribute('aria-expanded','false');
      this.find('.type-text input').value='';
    }
  }
  gesture(name,...values){
    if(!this.canInput)return;
    const gesture={[name]:Object.fromEntries(values.map((v,i)=>['_'+i,v]))};
    this.send('action',JSON.stringify({id:crypto.randomUUID(),instance:this.info.instance,frame:this.info.id,gesture}));
  }
  bindInput(){
    const c=this.canvas;
    this.inputPaused=false;
    this.find('.pause-input').onclick=()=>{
      if(this.readOnly||!this.online||this.closed)return;
      // Release held physical keys before blocking all further gestures.
      this.releaseKeys();
      this.inputPaused=!this.inputPaused;
      this.updateInput();
    };
    const pos=e=>{
      const r=c.getBoundingClientRect(),unit=x=>Math.max(0,Math.min(1,x));
      return [unit((e.clientX-r.left)/r.width),unit((e.clientY-r.top)/r.height)];
    };
    c.oncontextmenu=c.onauxclick=e=>e.preventDefault();
    c.onpointerdown=e=>{
      if(!e.isPrimary||!this.info)return;
      if(e.button===1||((this.inputPaused||this.readOnly)&&e.button===0)){
        e.preventDefault();this.cancelPointer();
        if(!this.viewport.level)return;
        const {width,height}=c.getBoundingClientRect();
        c.setPointerCapture(e.pointerId);
        this.pan={id:e.pointerId,x:e.clientX,y:e.clientY,width,height};
        c.classList.add('panning');
        return;
      }
      if(!this.canInput||this.pan||![0,2].includes(e.button))return;
      c.focus({preventScroll:true});c.setPointerCapture(e.pointerId);
      this.down={id:e.pointerId,button:e.button,x:e.clientX,y:e.clientY,start:pos(e)};
    };
    c.onpointerup=e=>{
      if(this.pan?.id===e.pointerId){this.cancelPointer();return;}
      const d=this.down;
      if(!d||d.id!==e.pointerId)return;
      this.down=null;
      if(d.button===2)this.gesture('secondaryClick',...pos(e));
      else if(Math.hypot(e.clientX-d.x,e.clientY-d.y)>4)this.gesture('padDrag',...d.start,...pos(e));
      else this.gesture('click',...pos(e));
    };
    c.onlostpointercapture=c.onpointercancel=e=>{
      if(this.down?.id===e.pointerId||this.pan?.id===e.pointerId)this.cancelPointer();
    };
    c.onpointermove=e=>{
      const p=this.pan;
      if(p?.id===e.pointerId){
        this.viewport.x-=(e.clientX-p.x)/p.width;
        this.viewport.y-=(e.clientY-p.y)/p.height;
        p.x=e.clientX;p.y=e.clientY;
        this.placePicture();
        return;
      }
      if(!this.canInput||p||this.down||e.buttons||!e.isPrimary||e.timeStamp-this.lastMove<24)return;
      this.lastMove=e.timeStamp;this.gesture('pointerMove',...pos(e));
    };
    c.addEventListener('wheel',e=>{
      e.preventDefault();
      if(this.pan||!this.info)return;
      const pixels=e.deltaMode===1?32:e.deltaMode===2?c.clientHeight:1;
      if(this.inputPaused||this.readOnly){
        if(e.timeStamp-this.wheelTime>300)this.wheelDelta=0;
        this.wheelTime=e.timeStamp;
        this.wheelDelta=(this.wheelDelta||0)+e.deltaY*pixels;
        if(Math.abs(this.wheelDelta)>=48){
          this.setZoom(this.viewport.level-Math.sign(this.wheelDelta),...pos(e));
          this.wheelDelta=0;
        }
        return;
      }
      if(!this.canInput)return;
      const d=Math.round(-e.deltaY*pixels*10000/c.clientHeight);
      if(d)this.gesture('scrollPixels',...pos(e),Math.min(12000,Math.max(-12000,d)));
    },{passive:false});
    const down=new Set();
    this.releaseKeys=()=>{
      this.cancelPointer();
      for(const code of down)this.gesture('keyEvent',code,false);
      down.clear();
    };
    window.addEventListener('blur',this.releaseKeys);
    c.onblur=this.releaseKeys;
    c.onkeyup=e=>{
      if(down.delete(e.code)){e.preventDefault();this.gesture('keyEvent',e.code,false);}
    };
    c.onkeydown=e=>{
      if(!this.canInput||e.isComposing||e.keyCode===229||e.key==='Process'||e.key==='Dead')return;
      const simple={Enter:'↩',Backspace:'⌫',Delete:'Del',ArrowUp:'↑',ArrowDown:'↓',ArrowLeft:'←',ArrowRight:'→',Escape:'Esc',Space:'space',
        Minus:'-',Equal:'=',BracketLeft:'[',BracketRight:']',Backslash:'\\',Semicolon:';',Quote:"'",Comma:',',Period:'.',Slash:'/',Backquote:'`'};
      if(this.physical&&e.code&&!['Unidentified','Fn'].includes(e.code)){
        if(e.code==='Delete'&&e.ctrlKey&&e.altKey||e.repeat&&!down.has(e.code))return;
        e.preventDefault();down.add(e.code);
        this.gesture('keyEvent',e.code,true);return;
      }
      if([...e.key].length===1&&!e.ctrlKey&&!e.metaKey&&!e.altKey){
        e.preventDefault();this.gesture('manualText',e.key);return;
      }
      const code=e.code||e.key;
      const key=simple[code]||(/^Key[A-Z]$/.test(code)?code.slice(-1).toLowerCase():/^Digit\d$/.test(code)?code.slice(-1):
        /^(F\d{1,2}|Numpad\w+|Insert|Tab|Home|End|PageUp|PageDown|CapsLock|NumLock)$/.test(code)?code:'');
      if(!key)return;
      e.preventDefault();
      this.gesture('manualKey',[e.ctrlKey&&'⌃',e.metaKey&&'⌘',e.altKey&&'⌥',e.shiftKey&&'⇧',key].filter(Boolean).join('|'));
    };
    const panel=this.find('.keyboard'),toggle=this.find('.keys');
    toggle.onclick=()=>{panel.hidden=!panel.hidden;toggle.setAttribute('aria-expanded',String(!panel.hidden));};
    const shortcuts={'复制':'⌘|c','粘贴':'⌘|v','撤销':'⌘|z','全选':'⌘|a','任务管理器':'⌃|⇧|Esc','切换应用':'⌥|Tab',
      '显示桌面':'Win|d','切换输入法':'inputSource','关闭窗口':'⌥|F4','Esc':'Esc','Tab':'Tab','Del':'Del','Home':'Home','End':'End','PgUp':'PageUp','PgDn':'PageDown'};
    for(let k=1;k<=24;k++)shortcuts['F'+k]='F'+k;
    for(const [label,key] of Object.entries(shortcuts)){
      const action=document.createElement('button');
      action.textContent=label;action.className='light';
      action.onclick=()=>{this.gesture('manualKey',key);c.focus();};
      this.find('.shortcuts').append(action);
    }
    const form=this.find('.type-text'),input=form.querySelector('input');
    form.onsubmit=e=>{
      e.preventDefault();
      if(!this.canInput||!input.value)return;
      this.gesture('manualText',input.value);input.value='';
    };
  }
}

const sessions=new Map();
let activeViewer,sequence=0;
function activate(view){
  if(activeViewer&&activeViewer!==view){
    activeViewer.background(true);
    activeViewer.root.hidden=true;
    sessions.get(activeViewer)?.removeAttribute('aria-current');
  }
  activeViewer=view;
  $('control-launch').hidden=!!view;
  if(view){
    view.root.hidden=false;
    view.background($('control').hidden);
    const tab=sessions.get(view);
    tab.setAttribute('aria-current','page');
    tab.scrollIntoView?.({block:'nearest',inline:'nearest'});
  }
}
window.showControl=visible=>activeViewer?.background(!visible);
window.closeViewers=()=>{
  for(const view of [...sessions.keys()])view.close();
  $('control-link').value='';
  $('tab-note').textContent='';
};
window.addEventListener('pagehide',closeViewers);
$('new-view').onclick=()=>{activate(null);$('control-link').focus();};
$('control-launch').onsubmit=e=>{
  e.preventDefault();
  if(phase!=='ready'||activeViewer)return;
  const link=$('control-link').value.trim();
  if(!link)return;
  $('control-link').value='';
  openRemote({link,relayOnly:$('relay-only').checked,bindName:takeDeviceName('viewer')});
};
function bindTabLabel(view,tab,original){
  const label=tab.querySelector('.tab-label'),rename=tab.querySelector('.rename'),close=tab.querySelector('.dismiss');
  const editor=view.editor,input=editor.querySelector('input');
  let alias='';
  function update(){
    label.textContent=alias||original;
    label.title=alias?alias+' · '+original:original;
    close.setAttribute('aria-label','断开 '+label.title);
    rename.setAttribute('aria-label','备注 '+label.title);
  }
  editor.querySelector('bdi').textContent=original;
  editor.querySelector('button[type=button]').onclick=()=>editor.close();
  editor.querySelector('form').onsubmit=e=>{
    e.preventDefault();
    if(!editor.open||view!==activeViewer||view.closed)return;
    alias=input.value.trim();
    update();
    editor.close();
    tab.scrollIntoView({block:'nearest',inline:'nearest'});
  };
  rename.onclick=()=>{
    if(view!==activeViewer||view.closed||view.backgrounded)return;
    view.releaseKeys();
    input.value=alias;
    editor.showModal();
    input.select();
  };
  update();
}
function openRemote(request,name){
  if(phase!=='ready')return;
  selectPage(false,true);
  if(sessions.size>=6){$('tab-note').textContent='最多同时连接 6 台设备。';return;}
  $('control-error').textContent=$('tab-note').textContent='';
  const tab=document.createElement('div'),label=document.createElement('button'),close=document.createElement('button');
  tab.className='tab';
  label.className='tab-label';
  const rename=document.createElement('button');
  rename.textContent='✎';rename.className='rename';rename.title='标签备注 · 仅本次连接';
  rename.setAttribute('aria-haspopup','dialog');
  close.textContent='×';close.className='dismiss';
  tab.append(label,rename,close);
  $('view-tabs').insertBefore(tab,$('new-view'));$('view-tabs').hidden=false;
  const root=$('viewer-template').content.firstElementChild.cloneNode(true);
  $('viewers').append(root);
  const view=new Viewer(root,request,reason=>{
    tab.remove();
    sessions.delete(view);
    if(activeViewer===view){activeViewer=null;activate([...sessions.keys()].at(-1));}
    $('view-tabs').hidden=!sessions.size;
    $('new-view').disabled=sessions.size>=6;
    if(reason)$('tab-note').textContent=label.title+' · '+reason;
    statusNow();
  });
  bindTabLabel(view,tab,name||'设备 '+(++sequence));
  sessions.set(view,tab);
  label.onclick=()=>activate(view);
  close.onclick=()=>view.close();
  $('new-view').disabled=sessions.size>=6;
  activate(view);
}
