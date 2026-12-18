'use strict';
(()=>{
  let socket,ready=false,retry,software=false;
  function connect(){
    if(!ready||socket||typeof VideoEncoder==='undefined')return;
    const url=new URL('encoder',location.href);
    url.protocol='ws:';
    const ws=socket=new WebSocket(url);
    ws.binaryType='arraybuffer';
    let encoder,signature,timestamp=0,pending,timer,generation=0;
    let previous,previousID,previousWidth,active,spare;
    // The local bridge reuses identical scanlines from its last successful
    // encode. Never accept a patch for another connection or geometry.
    function pixels(buffer,head,width,height){
      const stride=width*4, total=stride*height;
      if(!head.getUint8(1)){
        if(buffer.byteLength!==16+total)throw Error();
        return new Uint8Array(buffer,16);
      }
      if(head.getUint8(1)!==1||head.getUint32(16)!==previousID||width!==previousWidth||previous?.length!==total||
         total>16*1024*1024||buffer.byteLength<20+2*height)throw Error();
      const raw=spare?.length===total?spare:new Uint8Array(total);
      const patch=new Uint8Array(buffer);
      let pos=20+height*2;
      for(let y=0;y<height;){
        const index=head.getUint16(20+y*2);
        const literal=index===65535;
        if(!literal && (index&0x8000)){
          const offset=(index&0x7fff)*stride;
          const left=head.getUint16(pos)*4, size=head.getUint16(pos+2)*4;
          pos+=4;
          if(offset+stride>total||size===0||left+size>stride||pos+size>patch.length)throw Error();
          raw.set(previous.subarray(offset,offset+stride),y*stride);
          raw.set(patch.subarray(pos,pos+size),y*stride+left);
          pos+=size;
          y++;
          continue;
        }
        let run=1;
        while(y+run<height&&(literal||index+run<height)&&head.getUint16(20+(y+run)*2)===(literal?65535:index+run))run++;
        const source=literal?patch:previous;
        const offset=literal?pos:index*stride;
        const end=offset+run*stride;
        if(end>source.length)throw Error();
        raw.set(source.subarray(offset,end),y*stride);
        if(literal)pos=end;
        y+=run;
      }
      if(pos!==patch.length)throw Error();
      return raw;
    }
    const reset=()=>{
      generation++;
      clearTimeout(timer);
      if(encoder&&encoder.state!=='closed')encoder.close();
      encoder=null;
      pending=null;
      active=null;
    };
    ws.onclose=()=>{
      reset();
      previous=spare=null;
      if(socket===ws){
        socket=null;
        if(ready)retry=setTimeout(connect,2000);
      }
    };
    function encode(buffer){
      const head=new DataView(buffer);
      const width=head.getUint16(2),height=head.getUint16(4),framerate=head.getUint16(6),bitrate=head.getUint32(8);
      const next=[width,height,framerate,bitrate].join(':');
      const configure=!encoder||signature!==next;
      if(configure)reset();
      const epoch=generation;
      pending=buffer;
      const fail=()=>{
        if(epoch!==generation)return;
        const current=pending;
        reset();
        if(!software&&current&&ws.readyState===WebSocket.OPEN){
          software=true;
          encode(current);
        }else ws.close();
      };
      function output(chunk){
        if(epoch!==generation||!pending||chunk.timestamp!==timestamp)return;
        if(ws.readyState!==WebSocket.OPEN||chunk.byteLength>1500000)return fail();
        clearTimeout(timer);
        const packet=new Uint8Array(4+chunk.byteLength);
        previousID=new DataView(pending).getUint32(12);
        new DataView(packet.buffer).setUint32(0,previousID);
        if(active.length<=16*1024*1024){
          spare=previous;
          previous=active;
          previousWidth=new DataView(pending).getUint16(2);
        }else previous=spare=null;
        active=null;
        pending=null;
        chunk.copyTo(packet.subarray(4));
        ws.send(packet);
      }
      try{
        if(configure){
          signature=next;
          const blocks=Math.ceil(width/16)*Math.ceil(height/16);
          const level=blocks<=3600&&framerate<=30?'1f':blocks<=8192&&framerate<=30?'28':blocks<=8704&&blocks*framerate<=522240?'2a':'34';
          encoder=new VideoEncoder({output,error:fail});
          encoder.configure({codec:'avc1.4200'+level,width,height,framerate,bitrate,latencyMode:'realtime',bitrateMode:framerate>60&&!software?'constant':'variable',
            hardwareAcceleration:software?'prefer-software':'no-preference',avc:{format:'annexb'}});
        }
        // A stalled hardware driver must not black out the first picture.
        timer=setTimeout(fail,600);
        active=pixels(buffer,head,width,height);
        const frame=new VideoFrame(active,{format:'BGRX',codedWidth:width,codedHeight:height,
          timestamp:timestamp+=Math.round(1e6/framerate)});
        try{encoder.encode(frame,{keyFrame:configure||!!head.getUint8(0)});}finally{frame.close();}
      }catch{fail();}
    }
    ws.onmessage=event=>{
      if(event.data==='stop'){reset();previous=spare=previousID=null;return;}
      encode(event.data);
    };
  }
  function enable(enabled){
    if(ready===enabled)return;
    ready=enabled;
    clearTimeout(retry);
    if(enabled)connect();
    else {socket?.close();socket=null;}
  }
  // Encoding must not share the UI/input/paint queue. Keep the encoder
  // socket in this same-origin worker; no raw pixels cross postMessage.
  if(typeof window==='undefined'){
    if(typeof VideoEncoder==='undefined')postMessage('fallback');
    else enable(true);
    return;
  }
  let worker;
  window.encoderAvailable=enabled=>{
    if(!enabled){
      worker?.terminate();
      worker=null;
      enable(false);
      return;
    }
    if(worker||ready)return;
    try{
      const instance=worker=new Worker(new URL('encoder.js',location.href));
      const fallback=()=>{
        if(worker!==instance)return;
        instance.terminate();
        worker=null;
        enable(true);
      };
      instance.onmessage=e=>{if(e.data==='fallback')fallback();};
      instance.onerror=fallback;
    }catch{enable(true);}
  };
  window.addEventListener('pagehide',()=>encoderAvailable(false));
})();
