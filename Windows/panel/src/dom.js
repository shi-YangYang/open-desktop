export const $ = id => document.getElementById(id);

export function takeDeviceName(role){
  const mark=$(role+'-bind'),field=$(role+'-name');
  const value=mark.checked?field.value.trim():'';
  mark.checked=false;
  field.value='';field.hidden=true;field.required=false;
  return value;
}
