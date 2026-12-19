// The remote name is only a suggestion in the final, user-initiated save.
// Until then the browser owns a private, randomly named, disk-backed file.
export class FileSpool {
  static async open(){
    const root=await navigator.storage.getDirectory();
    const handle=await root.getFileHandle('spark-'+crypto.randomUUID(),{create:true});
    const file=new FileSpool();
    file.root=root;
    file.handle=handle;
    try{
      file.writer=await handle.createWritable();
      return file;
    }catch(error){
      await file.discard();
      throw error;
    }
  }
  async finish(){
    await this.writer.close();
    this.writer=null;
    this.blob=await this.handle.getFile();
  }
  async save(name){
    if(window.showSaveFilePicker){
      const controller=this.controller=new AbortController();
      const target=await window.showSaveFilePicker({suggestedName:name});
      controller.signal.throwIfAborted();
      const output=await target.createWritable();
      await this.blob.stream().pipeTo(output,{signal:controller.signal});
      return true;
    }
    // A WebView download has no completion callback. Keep its source until
    // explicit cleanup, not a timer that could cut off a large download.
    this.url??=URL.createObjectURL(this.blob);
    const link=document.createElement('a');
    link.download=name;link.href=this.url;link.click();
    return false;
  }
  async discard(){
    if(this.url)URL.revokeObjectURL(this.url);
    this.controller?.abort();
    if(this.writer)await this.writer.abort().catch(()=>{});
    await this.root.removeEntry(this.handle.name).catch(()=>{});
  }
}
