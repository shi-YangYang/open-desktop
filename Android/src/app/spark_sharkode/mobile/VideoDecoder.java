package app.spark_sharkode.mobile;

import android.media.MediaCodec;
import android.media.MediaCodecInfo;
import android.media.MediaCodecList;
import android.media.MediaFormat;
import android.os.Build;
import android.view.Surface;
import java.io.IOException;
import java.nio.ByteBuffer;
import java.util.Locale;

final class VideoDecoder {
    private static final String AVC="video/avc";

    // Some chipsets expose a separate low-latency component, not the default AVC decoder.
    private static String preferred(int w,int h,int hz){
        if(Build.VERSION.SDK_INT<29)return null;
        String hardware=null;int best=-1;
        for(MediaCodecInfo info:new MediaCodecList(MediaCodecList.REGULAR_CODECS).getCodecInfos()){
            if(info.isEncoder()||info.isAlias()||!info.isHardwareAccelerated())continue;
            try{
                MediaCodecInfo.CodecCapabilities caps=info.getCapabilitiesForType(AVC);
                if(!caps.getVideoCapabilities().isSizeSupported(w,h))continue;
                MediaCodecInfo.VideoCapabilities video=caps.getVideoCapabilities();
                int score=video.areSizeAndRateSupported(w,h,60)?4:0;
                if(Build.VERSION.SDK_INT>=30&&caps.isFeatureSupported(MediaCodecInfo.CodecCapabilities.FEATURE_LowLatency))score+=2;
                if(hz>60&&video.areSizeAndRateSupported(w,h,hz))score++;
                if(score>best){hardware=info.getName();best=score;}
            }catch(IllegalArgumentException ignored){}
        }
        return hardware;
    }

    static String software(int w,int h){
        for(MediaCodecInfo info:new MediaCodecList(MediaCodecList.REGULAR_CODECS).getCodecInfos()){
            String name=info.getName();
            if(info.isEncoder()||!(name.equalsIgnoreCase("c2.android.avc.decoder")||name.equalsIgnoreCase("OMX.google.h264.decoder")))continue;
            try{
                if(info.getCapabilitiesForType(AVC).getVideoCapabilities().isSizeSupported(w,h))return name;
            }catch(IllegalArgumentException ignored){}
        }
        return null;
    }

    static MediaCodec open(int w,int h,byte[] sps,byte[] pps,Surface surface,StreamMeter meter,String alternative)throws IOException{
        for(int attempt=alternative==null?0:-1;attempt<4;attempt++){
            MediaCodec codec=null;
            try{
                String pick=attempt<0?alternative:attempt<=1?preferred(w,h,meter.requestedHz):null;
                codec=pick==null?MediaCodec.createDecoderByType(AVC):MediaCodec.createByCodecName(pick);
                MediaFormat f=MediaFormat.createVideoFormat(AVC,w,h);
                f.setInteger(MediaFormat.KEY_MAX_INPUT_SIZE,AvcHeader.MAX_FRAME);
                f.setByteBuffer("csd-0",ByteBuffer.wrap(sps));
                f.setByteBuffer("csd-1",ByteBuffer.wrap(pps));
                String name=codec.getName().toLowerCase(Locale.ROOT);
                if(attempt>=0&&attempt<3){
                    f.setInteger(MediaFormat.KEY_PRIORITY,0);
                    f.setInteger(MediaFormat.KEY_FRAME_RATE,60);
                    f.setInteger(MediaFormat.KEY_OPERATING_RATE,attempt==0?meter.requestedHz:60);
                    if(Build.VERSION.SDK_INT>=30)f.setInteger(MediaFormat.KEY_LOW_LATENCY,1);
                    if(attempt<=1){
                        if(name.contains("mtk")||name.contains("mediatek"))f.setInteger("vdec-lowlatency",1);
                        if(DecoderTrial.qualcomm(name)){
                            // Both hosts encode without B frames. Request decode order
                            // so legacy OMX need not retain a presentation reorder queue.
                            if(attempt==0)f.setInteger("vendor.qti-ext-dec-picture-order.enable",1);
                            f.setInteger("vendor.qti-ext-dec-low-latency.enable",1);
                        }else if(attempt==1){codec.release();continue;}
                    }
                }
                codec.configure(f,surface,null,0);
                codec.start();
                meter.decoder(codec.getName()+(attempt<0?"（软件解码）":""),attempt<3);
                return codec;
            }catch(IOException|RuntimeException failure){
                if(codec!=null)codec.release();
                if(attempt==3)throw failure;
            }
        }
        throw new IOException("无法启动视频解码器");
    }
}
