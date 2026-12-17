package app.spark_sharkode.mobile;

import java.io.IOException;

// AVC SPS (H.264 7.3.2.1). Decoder geometry belongs to the new keyframe,
// not to the last JPEG or the phone's display surface.
final class AvcHeader {
    static final int MAX_FRAME=1_500_000;
    private final byte[] rbsp;
    private int size,bit;

    private AvcHeader(byte[] sps)throws IOException{
        if(sps.length<9||sps.length>65540||(sps[4]&31)!=7)throw invalid();
        rbsp=new byte[sps.length];
        int zeros=0;
        for(int i=5;i<sps.length;i++){
            if(zeros==2&&sps[i]==3){zeros=0;continue;}
            rbsp[size++]=sps[i];
            zeros=sps[i]==0?zeros+1:0;
        }
    }
    private static IOException invalid(){return new IOException("视频参数无效，请重新连接");}
    private int bits(int n)throws IOException{
        if(bit+n>size*8)throw invalid();
        int v=0;
        while(n-->0){v=(v<<1)|((rbsp[bit/8]>>(7-bit%8))&1);bit++;}
        return v;
    }
    private int ue()throws IOException{
        int n=0;
        while(bits(1)==0)if(++n>20)throw invalid();
        return (1<<n)-1+bits(n);
    }
    private void scaling(int length)throws IOException{
        int last=8,next=8;
        for(int i=0;i<length;i++){
            if(next!=0){
                int v=ue();
                next=(last+((v&1)==0?-v/2:(v+1)/2))&255;
            }
            if(next!=0)last=next;
        }
    }
    static int[] dimensions(byte[] sps)throws IOException{return new AvcHeader(sps).read();}
    private int[] read()throws IOException{
        int profile=bits(8);bits(16);ue();
        int chroma=1;
        if(profile!=66&&profile!=77&&profile!=88){
            chroma=ue();
            if(chroma>3)throw invalid();
            boolean separate=chroma==3&&bits(1)!=0;
            ue();ue();bits(1);
            if(bits(1)!=0)for(int i=0;i<(chroma==3?12:8);i++)
                if(bits(1)!=0)scaling(i<6?16:64);
            if(separate)chroma=0;
        }
        ue();
        int poc=ue();
        if(poc==0)ue();
        else if(poc==1){
            bits(1);ue();ue();
            int count=ue();if(count>255)throw invalid();
            while(count-->0)ue();
        }else if(poc!=2)throw invalid();
        ue();bits(1);
        int w=16*(ue()+1),h=16*(ue()+1),factor=2-bits(1);
        h*=factor;
        if(factor==2)bits(1);
        bits(1);
        if(bits(1)!=0){
            w-=(ue()+ue())*(chroma==1||chroma==2?2:1);
            h-=(ue()+ue())*factor*(chroma==1?2:1);
        }
        if(w<1||h<1||w>4096||h>4096)throw invalid();
        return new int[]{w,h};
    }
}
