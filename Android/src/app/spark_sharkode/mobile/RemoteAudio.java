package app.spark_sharkode.mobile;

import android.media.AudioAttributes;
import android.media.AudioFormat;
import android.media.AudioTrack;
import android.util.Base64;

final class RemoteAudio {
    private AudioTrack track;
    synchronized boolean enabled(){return track!=null;}
    synchronized boolean start(){
        stop();
        try{
            int min=AudioTrack.getMinBufferSize(16000,AudioFormat.CHANNEL_OUT_MONO,AudioFormat.ENCODING_PCM_16BIT);
            track=new AudioTrack.Builder()
                .setAudioAttributes(new AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_MEDIA).build())
                .setAudioFormat(new AudioFormat.Builder().setEncoding(AudioFormat.ENCODING_PCM_16BIT)
                    .setSampleRate(16000).setChannelMask(AudioFormat.CHANNEL_OUT_MONO).build())
                .setBufferSizeInBytes(Math.max(min,640*2*4)).setTransferMode(AudioTrack.MODE_STREAM).build();
            track.play();return true;
        }catch(RuntimeException unavailable){stop();return false;}
    }
    synchronized void play(String input){
        if(track==null||input.length()>900)return;
        byte[] bytes;
        try{bytes=Base64.decode(input,Base64.NO_WRAP);}catch(IllegalArgumentException invalid){return;}
        if(bytes.length!=640)return;
        short[] frames=new short[640];
        for(int i=0;i<640;i++){
            int u=(~bytes[i])&255;
            int level=(((u&15)*8+132)<<((u>>4)&7))-132;
            frames[i]=(short)((u&128)!=0?-level:level);
        }
        track.write(frames,0,frames.length,AudioTrack.WRITE_NON_BLOCKING);
    }
    synchronized void stop(){
        if(track!=null){track.release();track=null;}
    }
}
