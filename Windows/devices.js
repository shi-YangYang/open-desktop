'use strict';
function takeDeviceName(role){
  const mark=$(role+'-bind'),field=$(role+'-name');
  const value=mark.checked?field.value.trim():'';
  mark.checked=false;
  field.hidden=true;field.required=false;
  return value;
}

(()=>{
  let enabled=false,version=0,busy=false,latest=[],timer,locked=false,canView=true;
  const list=$('device-list'),search=$('device-search'),onlineOnly=$('device-online'),role=$('device-role');
  const cards=[];
  function filter(){
    const query=search.value.trim().toLowerCase();
    let shown=0,online=0,pinned=false;
    for(const {card,row,name,available} of cards){
      const priority=row.role==='host'&&(!!row.request||row.trustedUntil*1000>Date.now());
      const match=(!onlineOnly.checked||available)&&(!role.value||row.role===role.value)&&
        (!query||name.toLowerCase().includes(query)||row.id.toLowerCase().includes(query));
      card.classList.toggle('priority',priority);
      card.hidden=!priority&&!match;
      if(priority&&!match)pinned=true;
      if(available)online++;
      if(!card.hidden)shown++;
    }
    $('device-filters').hidden=!cards.length;
    $('device-count').textContent='在线 '+online+' / '+cards.length+' · '+(shown?'显示 '+shown+' 台':'没有匹配的设备')+
      (pinned?' · 连接请求和有效授权始终显示':'');
    $('device-clear').disabled=!search.value&&!onlineOnly.checked&&!role.value;
  }
  function resetFilter(){
    search.value=role.value='';
    onlineOnly.checked=false;
    filter();
  }
  // Keep the actual request cards and their consent fields intact while typing.
  search.oninput=onlineOnly.onchange=role.onchange=filter;
  $('device-clear').onclick=resetFilter;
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
    const armed=latest.filter(row=>row.role==='host'&&row.trustedUntil*1000>Date.now());
    $('armed-banner').hidden=!armed.length;
    $('armed-banner').querySelector('span').textContent=armed.map(row=>row.viewer+' 至 '+new Date(row.trustedUntil*1000).toLocaleTimeString()).join('、');
    const requests=latest.filter(row=>row.request&&row.role==='host');
    $('requests').hidden=!requests.length||locked;
    $('device-tab').toggleAttribute('data-waiting',!!requests.length);
    $('show-request').textContent=requests.length?requests[0].viewer+' 请求连接 · 查看并授权':'';
    list.replaceChildren();
    cards.length=0;
    if(!latest.length)list.textContent='还没有绑定设备';
    for(const row of latest){
      const host=row.role==='host',online=host?row.viewerOnline:row.hostOnline;
      const name=host?row.viewer:row.host;
      const allowed=key=>row.rights?.[key]!==false;
      const disabled=!allowed('enabled'),readOnly=!allowed('control');
      const card=document.createElement('article');
      card.className='card';
      const title=document.createElement('h3'),detail=document.createElement('small'),tools=document.createElement('div');
      title.textContent=name;
      detail.textContent=(online?'在线':'离线')+' · '+(host?'可请求控制本机':'可发起连接')+' · '+row.id.slice(0,8);
      if(disabled)detail.textContent='管理员已停用 · '+row.id.slice(0,8);
      else{
        if(readOnly)detail.textContent=(online?'在线':'离线')+' · 仅查看 · '+row.id.slice(0,8);
        if(online)detail.className='online';
      }
      tools.className='tools';
      function button(label,style,action,disabled=false){
        const node=document.createElement('button');
        node.textContent=label;node.className=style;node.onclick=action;
        node.disabled=busy||disabled;tools.append(node);
      }
      button('解除绑定','text forget',()=>{
        if(confirm('解除与「'+name+'」的绑定？相关连接将立即断开。'))act('forget',row);
      });
      if(!host)button('连接','',()=>openRemote({device:row.id,relayOnly:$('relay-only').checked},row.host),disabled||!online||!canView);
      if(host&&!disabled&&allowed("unattended")){
        if(row.trustedUntil*1000>Date.now()){
          detail.textContent+=' · 无人值守至 '+new Date(row.trustedUntil*1000).toLocaleString();
          button('撤销无人值守','light',()=>act('disarm',row));
        }else{
          const hours=document.createElement('select');
          hours.setAttribute('aria-label','授权时长');
          for(const n of [1,8,24])hours.add(new Option(n+' 小时',n));
          tools.append(hours);
          button('授权无人值守','light',()=>act('arm',row,Number(hours.value)),locked);
        }
      }
      if(host&&!disabled&&row.request){
        const prompt=document.createElement('p');
        prompt.textContent=readOnly?'此设备请求查看桌面（不能控制键鼠），同意仅对本次有效。':'此设备请求查看桌面并控制键鼠，同意仅对本次有效。';
        card.append(prompt);
        button('拒绝','light',()=>act('decline',row));
        const clip=document.createElement('input'),label=document.createElement('label');
        clip.type='checkbox';label.className='checkline';label.append(clip,'允许文本剪贴板');card.append(label);
        const files=document.createElement('input'),fileLabel=document.createElement('label');
        files.type='checkbox';fileLabel.className='checkline';fileLabel.append(files,'允许文件传输');card.append(fileLabel);
        const sound=document.createElement('input'),soundLabel=document.createElement('label');
        sound.type='checkbox';soundLabel.className='checkline';soundLabel.append(sound,'允许共享所有系统声音（不含麦克风）');card.append(soundLabel);
        label.hidden=!allowed('clipboard');fileLabel.hidden=!allowed('files');soundLabel.hidden=!allowed('sound');
        const privacy=document.createElement('input'),screenLabel=document.createElement('label');
        privacy.type='checkbox';screenLabel.className='checkline';screenLabel.append(privacy,'本机隐私屏 · Ctrl + Shift + F11 断开恢复');card.append(screenLabel);
        button('同意本次','',()=>{
          if(privacy.checked&&!confirm('启用隐私屏？本机按 Ctrl + Shift + F11 可断开恢复。'))return;
          act('accept',row,0,{clipboard:clip.checked,files:files.checked,sound:sound.checked,privacy:privacy.checked});
        },locked);
      }
      card.prepend(title,detail);card.append(tools);
      cards.push({card,row,name,available:!!online&&!disabled});
      list.append(card);
    }
    filter();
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
      const trusted=rows.find(row=>row.role==='host'&&row.request&&row.trustedUntil*1000>Date.now());
      if(trusted&&!locked){await act('automatic',trusted);return;}
      if(JSON.stringify(rows)!==JSON.stringify(latest)||!list.childNodes.length){
        latest=rows;render();
      }
      $('device-error').textContent='';
    }catch{
      if(stamp===version){latest=latest.filter(row=>row.role==='host'&&row.trustedUntil*1000>Date.now()).map(row=>({...row,request:'',viewerOnline:false}));render();$('device-error').textContent='暂时无法获取设备状态，正在重试。';}
    }finally{
      if(enabled&&stamp===version)timer=setTimeout(refresh,6000);
    }
  }
  async function act(op,row,hours=0,options={}){
    if(busy||!enabled)return;
    busy=true;++version;render();
    let message='';
    try{
      const res=await fetch('devices',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({op,id:row.id,request:row.request,hours,options})});
      if(!res.ok)throw Error();
      if(op==='accept'||op==='automatic')selectPage(false);
      await statusNow();
    }catch{message='操作未完成，请检查设备或重新请求。';}
    finally{
      busy=false;
      render();
      if(op==='automatic')timer=setTimeout(refresh,6000);else await refresh();
      if(message)$('device-error').textContent=message;
    }
  }
  window.deviceStatus=data=>{
    const next=!!(data.viewers||data.active||data.installed);
    const ok=!data.active&&!data.installed&&!(data.viewers>=6);
    if(locked!==next||canView!==ok){locked=next;canView=ok;render();}
  };
  window.devicesAvailable=ready=>{
    if(ready===enabled)return;
    enabled=ready;
    if(ready)refresh();
    else{
      ++version;clearTimeout(timer);
      latest=[];render();resetFilter();$('bind-state').textContent='';
      for(const role of ['viewer','host'])takeDeviceName(role);
    }
  };
  $('disarm-all').onclick=async()=>{await changeShare('stop','');await refresh();};
  $('device-refresh').onclick=refresh;
  $('show-request').onclick=$('device-tab').onclick=()=>{selectPage(false,false,true);refresh();};
})();
