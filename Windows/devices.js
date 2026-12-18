'use strict';
function takeDeviceName(role){
  const mark=$(role+'-bind'),field=$(role+'-name');
  const value=mark.checked?field.value.trim():'';
  mark.checked=false;
  field.hidden=true;field.required=false;
  return value;
}

(()=>{
  let enabled=false,version=0,busy=false,latest=[],timer,locked=false;
  const list=$('device-list');
  for(const role of ['host','viewer']){
    const mark=$(role+'-bind'),input=$(role+'-name');
    mark.onchange=()=>{
      input.hidden=!mark.checked;
      input.required=mark.checked;
      input.pattern='.*\\S.*';
      if(mark.checked)input.focus();
    };
  }
  function render(){
    const requests=latest.filter(row=>row.request&&row.role==='host');
    $('requests').hidden=!requests.length||locked;
    $('device-tab').toggleAttribute('data-waiting',!!requests.length);
    $('show-request').textContent=requests.length?requests[0].viewer+' 请求连接 · 查看并授权':'';
    list.replaceChildren();
    if(!latest.length)list.textContent='还没有绑定设备';
    for(const row of latest){
      const host=row.role==='host',online=host?row.viewerOnline:row.hostOnline;
      const name=host?row.viewer:row.host;
      const card=document.createElement('article');
      card.className='card';
      const title=document.createElement('h3'),detail=document.createElement('small'),tools=document.createElement('div');
      title.textContent=name;
      detail.textContent=(online?'在线':'离线')+' · '+(host?'可请求控制本机':'可发起连接')+' · '+row.id.slice(0,8);
      if(online)detail.className='online';
      tools.className='tools';
      function button(label,style,action,disabled=false){
        const node=document.createElement('button');
        node.textContent=label;node.className=style;node.onclick=action;
        node.disabled=busy||disabled;tools.append(node);
      }
      button('解除绑定','text forget',()=>{
        if(confirm('解除与「'+name+'」的绑定？相关连接将立即断开。'))act('forget',row);
      });
      if(!host)button('连接','',()=>openRemote({device:row.id,relayOnly:$('relay-only').checked}),!online||locked);
      if(host&&row.request){
        const prompt=document.createElement('p');
        prompt.textContent='此设备请求查看桌面并控制键鼠，同意仅对本次有效。';
        card.append(prompt);
        button('拒绝','light',()=>act('decline',row));
        button('同意本次','',()=>act('accept',row),locked);
      }
      card.prepend(title,detail);card.append(tools);
      list.append(card);
    }
  }
  async function refresh(){
    if(!enabled||busy)return;
    const stamp=++version;
    clearTimeout(timer);
    try{
      const res=await fetch('devices',{cache:'no-store'});
      if(!res.ok)throw Error();
      const rows=await res.json();
      if(stamp!==version)return;
      if(!Array.isArray(rows))throw Error();
      if(JSON.stringify(rows)!==JSON.stringify(latest)||!list.childNodes.length){
        latest=rows;render();
      }
      $('device-error').textContent='';
    }catch{
      if(stamp===version){latest=[];render();$('device-error').textContent='暂时无法获取设备状态，正在重试。';}
    }finally{
      if(enabled&&stamp===version)timer=setTimeout(refresh,6000);
    }
  }
  async function act(op,row){
    if(busy||!enabled)return;
    busy=true;++version;render();
    let message='';
    try{
      const res=await fetch('devices',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({op,id:row.id,request:row.request})});
      if(!res.ok)throw Error();
      if(op==='accept')selectPage(false);
      await statusNow();
    }catch{message='操作未完成，请检查设备或重新请求。';}
    finally{
      busy=false;
      render();await refresh();
      if(message)$('device-error').textContent=message;
    }
  }
  window.deviceStatus=data=>{
    const next=!!(data.viewers||data.active||data.installed);
    if(locked!==next){locked=next;render();}
  };
  window.devicesAvailable=ready=>{
    if(ready===enabled)return;
    enabled=ready;
    if(ready)refresh();
    else{
      ++version;clearTimeout(timer);
      latest=[];render();$('bind-state').textContent='';
      for(const role of ['viewer','host'])takeDeviceName(role);
    }
  };
  $('device-refresh').onclick=refresh;
  $('show-request').onclick=$('device-tab').onclick=()=>{selectPage(false,false,true);refresh();};
})();
