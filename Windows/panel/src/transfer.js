import { sha256 } from '@noble/hashes/sha2.js'
import { bytesToHex } from '@noble/hashes/utils.js'
import { $ } from './dom'
import { FileSpool } from './fileSpool'

const blockSize=24*1024, windowSize=4;
function fileName(name){
  if(typeof name!=='string'||!name.trim()||name.length>180||
    /[\\/:*?"<>|\x00-\x1f\u202a-\u202e\u2066-\u2069]/u.test(name)||
    /[. ]$/.test(name)||/^(con|prn|aux|nul|lpt[1-9]|com[1-9])(\.|$)/i.test(name))return '';
  return name;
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
    this.job?.spool?.discard();
    this.job=null;
    this.info.textContent=message;
    this.pick.disabled=false;
    this.cancel.hidden=this.ok.hidden=this.save.hidden=this.progress.hidden=true;
    this.progress.value=0;
  }
  dispose(){this.reset();this.root.remove();this.disposed=true;}
  abort(text){
    if(this.job&&!['reading','verified','saving'].includes(this.job.state))this.packet('cancel');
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
    if(!fileName(file.name)||!Number.isSafeInteger(file.size)){this.reset('文件名或大小无效');return;}
    const job={id:crypto.randomUUID(),name:file.name,file,size:file.size,state:'reading',pos:0,acked:0};
    this.show(job,'正在读取');
    this.progress.hidden=false;
    try{
      const hash=sha256.create();
      const step=1024*1024;
      for(let pos=0;pos<file.size;pos+=step){
        const chunk=await file.slice(pos,pos+step).arrayBuffer();
        if(this.job!==job)return;
        hash.update(new Uint8Array(chunk));
        this.progress.value=(pos+chunk.byteLength)/file.size;
        this.touch();
      }
      job.state='offered';
      this.progress.hidden=true;
      this.progress.value=0;
      this.show(job,'等待对方接收');
      this.packet('offer',{name:job.name,size:job.size,sha:bytesToHex(hash.digest())});
    }catch{if(this.job===job)this.reset('无法读取此文件');}
  }
  async accept(){
    const j=this.job;
    if(j?.state!=='invited')return;
    j.state='opening';
    this.ok.hidden=true;
    this.show(j,'正在准备接收');
    try{
      const spool=await FileSpool.open();
      if(this.job!==j){spool.discard();return;}
      j.spool=spool;
      j.hash=sha256.create();
      j.pending=0;
      j.state='receiving';
      this.progress.hidden=false;
      this.show(j,'正在接收');
      this.packet('accept');
    }catch{if(this.job===j)this.abort('无法创建临时文件，请检查可用空间');}
  }
  async pump(j){
    if(j.pumping)return;
    j.pumping=true;
    try{
      while(j.pos<j.size&&j.pos-j.acked<windowSize*blockSize){
        const start=j.pos;
        const bytes=new Uint8Array(await j.file.slice(start,start+blockSize).arrayBuffer());
        if(this.job!==j)return;
        if(bytes.length!==Math.min(blockSize,j.size-start))throw Error();
        j.pos+=bytes.length;
        this.packet('chunk',{offset:start,data:btoa(String.fromCharCode(...bytes))});
      }
      if(j.acked===j.size){j.state='sent';this.packet('end');}
    }catch{if(this.job===j)this.abort('文件读取中断，请重新选择');}
    finally{j.pumping=false;}
  }
  receive(m){
    if(this.disposed||m.type!=='file'||typeof m.id!=='string'||!/^[a-f0-9-]{36}$/i.test(m.id))return;
    const j=this.job;
    if(m.op==='offer'){
      if(j||!fileName(m.name)||!Number.isSafeInteger(m.size)||m.size<0||typeof m.sha!=='string'||!/^[0-9a-f]{64}$/.test(m.sha)){
        this.send({type:'file',id:m.id,op:'cancel'});return;
      }
      this.show({id:m.id,state:'invited',name:m.name,size:m.size,sha:m.sha,pos:0},'收到文件请求');
      this.ok.hidden=false;this.cancel.textContent='拒绝';
      return;
    }
    if(!j||j.id!==m.id||['reading','verified','saving'].includes(j.state))return;
    if(m.op==='cancel'){this.reset('对方取消或拒绝了传输');return;}
    this.touch();
    if(m.op==='accept'&&j.state==='offered'){
      j.state='sending';this.show(j,'正在发送');this.progress.hidden=false;
      this.pump(j);
    }else if(m.op==='ack'&&j.state==='sending'&&Number.isSafeInteger(m.offset)&&m.offset<=j.pos&&m.offset===Math.min(j.acked+blockSize,j.size)){
      j.acked=m.offset;this.progress.value=j.acked/(j.size||1);
      this.pump(j);
    }else if(m.op==='chunk'&&j.state==='receiving'&&j.pending<windowSize&&m.offset===j.pos&&typeof m.data==='string'&&m.data.length<=32768){
      try{
        const block=Uint8Array.from(atob(m.data),c=>c.charCodeAt(0));
        if(!block.length||block.length!==Math.min(blockSize,j.size-j.pos))throw Error();
        this.writeBlock(j,block);
      }catch{this.abort('文件块无效');}
    }else if(m.op==='end'&&j.state==='receiving'&&!j.pending&&j.pos===j.size){
      j.state='checking';this.verify(j);
    }else if(m.op==='verified'&&j.state==='sent')this.reset('对方已接收并通过校验 · '+j.name);
    else this.abort('文件传输次序异常');
  }
  // The file stream serializes writes. Only ACK a successful write, so a
  // slow disk cannot build up a queue larger than the protocol window.
  async writeBlock(j,block){
    const end=j.pos+block.length;
    j.pos=end;
    j.pending++;
    j.hash.update(block);
    try{
      await j.spool.writer.write(block);
      if(this.job!==j)return;
      j.pending--;
      this.progress.value=end/j.size;
      this.packet('ack',{offset:end});
    }catch{if(this.job===j)this.abort('写入临时文件失败，请检查可用空间');}
  }
  async verify(j){
    if(bytesToHex(j.hash.digest())!==j.sha){this.abort('文件校验失败，已丢弃');return;}
    try{
      await j.spool.finish();
      if(this.job!==j)return;
      j.state='verified';
      clearTimeout(this.timer);
      this.progress.hidden=true;this.save.hidden=false;
      this.cancel.textContent='丢弃';
      this.info.textContent='SHA-256 校验通过 · '+j.name+' · 仅保存可信文件';
      this.packet('verified');
    }catch{if(this.job===j)this.abort('临时文件保存失败，请检查可用空间');}
  }
  async download(){
    const j=this.job;
    if(j?.state!=='verified')return;
    j.state='saving';
    this.save.hidden=true;
    try{
      const saved=await j.spool.save(j.name);
      if(this.job!==j)return;
      if(saved){this.reset('已保存 · '+j.name);return;}
      j.state='verified';
      this.save.hidden=false;
      this.cancel.textContent='清理临时文件';
      this.info.textContent='已请求保存，下载完成后请清理临时文件 · '+j.name;
    }catch(error){
      if(this.job!==j)return;
      j.state='verified';
      this.save.hidden=false;
      this.info.textContent=(error.name==='AbortError'?'取消保存':'保存失败，请重试')+' · '+j.name;
    }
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
