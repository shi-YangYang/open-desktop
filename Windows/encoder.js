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
    const reset=()=>{
      generation++;
      clearTimeout(timer);
      if(encoder&&encoder.state!=='closed')encoder.close();
      encoder=null;
      pending=null;
    };
    ws.onclose=()=>{
      reset();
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
        new DataView(packet.buffer).setUint32(0,new DataView(pending).getUint32(12));
        pending=null;
        chunk.copyTo(packet.subarray(4));
        ws.send(packet);
      }
      try{
        if(configure){
          signature=next;
          const blocks=Math.ceil(width/16)*Math.ceil(height/16);
          const level=blocks<=3600&&framerate<=30?'1f':blocks<=8192&&framerate<=30?'28':blocks<=8704?'2a':'34';
          encoder=new VideoEncoder({output,error:fail});
          encoder.configure({codec:'avc1.4200'+level,width,height,framerate,bitrate,latencyMode:'realtime',
            hardwareAcceleration:software?'prefer-software':'no-preference',avc:{format:'annexb'}});
        }
        // A stalled hardware driver must not black out the first picture.
        timer=setTimeout(fail,600);
        const frame=new VideoFrame(new Uint8Array(buffer,16),{format:'BGRX',codedWidth:width,codedHeight:height,
          timestamp:timestamp+=Math.round(1e6/framerate)});
        try{encoder.encode(frame,{keyFrame:configure||!!head.getUint8(0)});}finally{frame.close();}
      }catch{fail();}
    }
    ws.onmessage=event=>{
      if(event.data==='stop'){reset();return;}
      encode(event.data);
    };
  }
  window.encoderAvailable=enabled=>{
    if(ready===enabled)return;
    ready=enabled;
    clearTimeout(retry);
    if(enabled)connect();
    else {socket?.close();socket=null;}
  };
  window.addEventListener('pagehide',()=>encoderAvailable(false));
})();
