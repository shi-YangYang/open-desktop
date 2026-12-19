package app.spark_sharkode.mobile;

// One bounded comparison per stream size. Decisions are applied only at an IDR.
// Compare decoder residence, queueing and the fraction actually rendered, not
// capture fps alone: the desktop can be stationary or change its refresh rate.
final class DecoderTrial {
    enum Action { KEEP, TRY_SOFTWARE, RESTORE }
    static boolean qualcomm(String name){
        return name.startsWith("omx.qcom.")||name.startsWith("c2.qti.")||name.startsWith("c2.qcom.");
    }
    private boolean testing,finished;
    private int baselineMs,baselinePercent;
    private long started;
    void reset(){testing=finished=false;}
    boolean finished(){return finished;}
    void abort(){testing=false;finished=true;}
    Action observe(long now,boolean eligible,int input,int shown,int matches,int queueMs,int decodeMs,int displayMs){
        if(finished)return Action.KEEP;
        boolean moving=input>=32;
        if(testing&&now-started>=10){abort();return Action.RESTORE;}
        if(!moving||matches<12){
            if(testing&&moving&&now-started>=4){abort();return Action.RESTORE;}
            return Action.KEEP;
        }
        int percent=100*shown/input;
        int latency=queueMs+decodeMs+displayMs;
        if(!testing){
            if(!eligible||queueMs>25||decodeMs<75)return Action.KEEP;
            baselineMs=latency;baselinePercent=percent;started=now;testing=true;
            return Action.TRY_SOFTWARE;
        }
        if(now-started<3)return Action.KEEP;
        // A faster decoder that loses substantially more pictures is not a win.
        boolean better=latency+20<baselineMs && percent+8>=baselinePercent && queueMs<45;
        finished=true;testing=false;
        return better?Action.KEEP:Action.RESTORE;
    }
}
