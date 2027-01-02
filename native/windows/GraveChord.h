#pragma once

// Track only the two physical keys needed for the chord. Key-up of 1 ends a hold.
struct GraveChord {
    enum class Key { grave, one, other };
    enum class Event { pass, consume, start, release, replay, replayAndPass };
    bool pending=false, used=false, oneHeld=false, active=false;
    Event route(Key key,bool down,bool modified,bool repeat=false){
        if(key==Key::grave){
            if(down){
                if(pending)return Event::consume;
                if(modified||repeat)return Event::pass;
                pending=true;
                used=false;
                return Event::consume;
            }
            if(!pending)return Event::pass;
            pending=false;
            return used?Event::consume:Event::replay;
        }
        if(key==Key::one && oneHeld){
            if(down)return Event::consume;
            oneHeld=false;
            if(active){active=false;return Event::release;}
            return Event::consume;
        }
        if(!pending||!down)return Event::pass;
        if(key==Key::one&&!modified&&!repeat){
            oneHeld=true;
            if(used)return Event::consume;
            used=active=true;
            return Event::start;
        }
        if(used)return Event::pass;
        used=true;
        return Event::replayAndPass;
    }
};
