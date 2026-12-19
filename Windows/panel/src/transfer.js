import { $ } from './dom'

const fileLimit=64*1024*1024,blockSize=24*1024;
function fileName(name){
  if(typeof name!=='string'||!name.trim()||name.length>180||
    /[\\/:*?"<>|\x00-\x1f\u202a-\u202e\u2066-\u2069]/u.test(name)||
    /[. ]$/.test(name)||/^(con|prn|aux|nul|lpt[1-9]|com[1-9])(\.|$)/i.test(name))return '';
  return name;
}
async function fileDigest(bytes){
  const sum=new Uint8Array(await crypto.subtle.digest('SHA-256',bytes));
  return Array.from(sum,b=>b.toString(16).padStart(2,'0')).join('');
}

// The same bounded protocol is used in either direction. At most four
// unacknowledged chunks; neither side ever receives a remote filesystem path.
export class Transfer {
  constructor(parent,send){
    this.send=send;
    this.root=$('file-template').content.firstElementChild.cloneNode(true);
    parent.append(this.root);
    this.find=s=>this.root.querySelector(s);
    this.info=this.find('p');
    this.progress=this.find('progress');
    this.picker=this.find('input');
    this.pick=this.find('.choose');
    this.ok=this.find('.accept');
    this.cancel=this.find('.reject');
    this.save=this.find('.save');
    this.pick.onclick=()=>this.picker.click();
    this.picker.onchange=()=>{
      const file=this.picker.files[0];
      this.picker.value='';
      if(file)this.offer(file);
    };
    this.ok.onclick=()=>this.accept();
    this.cancel.onclick=()=>this.abort('传输已取消');
    this.save.onclick=()=>this.download();
  }
  reset(message=''){
    clearTimeout(this.timer);
    this.job=null;
    this.info.textContent=message;
    this.pick.disabled=false;
    this.cancel.hidden=this.ok.hidden=this.save.hidden=this.progress.hidden=true;
    this.progress.value=0;
  }
  dispose(){this.reset();this.root.remove();this.disposed=true;}
  abort(text){
    if(this.job)this.send({type:'file',id:this.job.id,op:'cancel'});
    this.reset(text);
  }
  packet(op,extra={}){
    this.send({type:'file',id:this.job.id,op,...extra});
  }
  touch(){
    clearTimeout(this.timer);
    this.timer=setTimeout(()=>this.abort('文件传输已超时'),60000);
  }
  show(job,message){
    this.job=job;
    this.touch();
    this.info.textContent=message+' · '+job.name+' · '+job.size.toLocaleString()+' B';
    this.pick.disabled=true;
    this.cancel.hidden=false;
    this.cancel.textContent='取消';
  }
  async offer(file){
    if(this.job||this.disposed)return;
    if(!fileName(file.name)||file.size>fileLimit){this.reset('文件名无效或大小超过 64 MiB');return;}
    const job={id:crypto.randomUUID(),name:file.name,size:file.size,state:'reading',pos:0,acked:0};
    this.show(job,'正在读取');
    try{
      job.bytes=new Uint8Array(await file.arrayBuffer());
      if(this.job!==job)return;
      const sha=await fileDigest(job.bytes);
      if(this.job!==job)return;
      job.state='offered';
      this.show(job,'等待对方接收');
      this.packet('offer',{name:job.name,size:job.size,sha});
    }catch{if(this.job===job)this.reset('无法读取此文件');}
  }
  accept(){
    const j=this.job;
    if(j?.state!=='invited')return;
    try{j.bytes=new Uint8Array(j.size);}catch{this.abort('内存不足');return;}
    j.state='receiving';this.ok.hidden=true;this.progress.hidden=false;
    this.show(j,'正在接收');
    this.packet('accept');
  }
  pump(j){
    while(j.pos<j.size&&j.pos-j.acked<4*blockSize){
      const start=j.pos;
      j.pos=Math.min(j.pos+blockSize,j.size);
      this.packet('chunk',{offset:start,data:btoa(String.fromCharCode(...j.bytes.subarray(start,j.pos)))});
    }
    if(j.acked===j.size){j.state='sent';this.packet('end');}
  }
  receive(m){
    if(this.disposed||m.type!=='file'||typeof m.id!=='string'||!/^[a-f0-9-]{36}$/i.test(m.id))return;
    const j=this.job;
    if(m.op==='offer'){
      if(j||!fileName(m.name)||!Number.isSafeInteger(m.size)||m.size<0||m.size>fileLimit||typeof m.sha!=='string'||!/^[0-9a-f]{64}$/.test(m.sha)){
        this.send({type:'file',id:m.id,op:'cancel'});return;
      }
      this.show({id:m.id,state:'invited',name:m.name,size:m.size,sha:m.sha,pos:0},'收到文件请求');
      this.ok.hidden=false;this.cancel.textContent='拒绝';
      return;
    }
    if(!j||j.id!==m.id||j.state==='verified')return;
    if(m.op==='cancel'){this.reset('对方取消或拒绝了传输');return;}
    this.touch();
    if(m.op==='accept'&&j.state==='offered'){
      j.state='sending';this.show(j,'正在发送');this.progress.hidden=false;
      this.pump(j);
    }else if(m.op==='ack'&&j.state==='sending'&&Number.isInteger(m.offset)&&m.offset<=j.pos&&m.offset===Math.min(j.acked+blockSize,j.size)){
      j.acked=m.offset;this.progress.value=j.acked/(j.size||1);
      this.pump(j);
    }else if(m.op==='chunk'&&j.state==='receiving'&&m.offset===j.pos&&typeof m.data==='string'&&m.data.length<=32768){
      try{
        const block=Uint8Array.from(atob(m.data),c=>c.charCodeAt(0));
        if(!block.length||block.length!==Math.min(blockSize,j.size-j.pos))throw Error();
        j.bytes.set(block,j.pos);j.pos+=block.length;
        this.progress.value=j.pos/j.size;
        this.packet('ack',{offset:j.pos});
      }catch{this.abort('文件块无效');}
    }else if(m.op==='end'&&j.state==='receiving'&&j.pos===j.size){
      j.state='checking';this.verify(j);
    }else if(m.op==='verified'&&j.state==='sent')this.reset('对方已接收并通过校验 · '+j.name);
    else this.abort('文件传输次序异常');
  }
  async verify(j){
    try{
      const digest=await fileDigest(j.bytes);
      if(this.job!==j)return;
      if(digest!==j.sha)throw Error();
      j.state='verified';this.packet('verified');
      clearTimeout(this.timer);
      this.progress.hidden=true;this.save.hidden=false;
      this.cancel.textContent='丢弃';
      this.info.textContent='SHA-256 校验通过 · '+j.name+' · 仅保存可信文件';
    }catch{if(this.job===j)this.abort('文件校验失败，已丢弃');}
  }
  download(){
    const j=this.job;
    if(j?.state!=='verified')return;
    const url=URL.createObjectURL(new Blob([j.bytes],{type:'application/octet-stream'}));
    const link=document.createElement('a');
    link.download=j.name;link.href=url;link.click();
    setTimeout(()=>URL.revokeObjectURL(url),30000);
    this.reset('已请求保存 · '+j.name);
  }
}

export function setupHostTools(){
  let id='',ws,transfer;
  const root=$('host-tools');
  function clear(){
    transfer?.dispose();transfer=null;
    root.hidden=true;
  }
  const hostTools=next=>{
    next=next||'';
    if(id===next)return;
    id=next;
    ws?.close();ws=null;
    clear();
    if(!id)return;
    const url=new URL('side/'+encodeURIComponent(id),location.href);
    url.protocol='ws:';
    const socket=ws=new WebSocket(url);
    socket.onmessage=event=>{
      if(ws!==socket)return;
      const msg=JSON.parse(event.data);
      if(msg.type==='share'&&msg.files){
        root.hidden=false;
        transfer=new Transfer(root,m=>{if(socket.readyState===WebSocket.OPEN)socket.send(JSON.stringify(m));});
      }else if(msg.type==='file')transfer?.receive(msg);
    };
    socket.onclose=()=>{if(socket===ws){id='';clear();}};
  };
  window.addEventListener('pagehide',()=>hostTools(''));
  return hostTools;
}
