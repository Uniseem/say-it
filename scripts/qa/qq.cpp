#include "../../native/windows/QQPlaceholder.h"
#include "../../native/windows/GraveChord.h"
#include <cassert>
#include <cstdio>
#include <string>

struct Editor {
    bool focused=true, whole=true, child=false;
    std::wstring text=L"\ufffc";
    double bounds[4]={30,60,0,0};
    int reads=0;
    bool focusedQQ() const {return focused;}
    bool wholeDocument() const {return whole;}
    bool singleMarker() {++reads;return qq::singleMarker(text.data(),text.size());}
    bool noAttachment() const {return !child;}
    bool zeroSizeRange() const {return qq::zeroSize(bounds,4);}
};

int main() {
    using K=GraveChord::Key;
    using E=GraveChord::Event;
    GraveChord chord;
    assert(chord.route(K::grave,true,true)==E::pass);
    assert(chord.route(K::one,true,false)==E::pass);
    assert(chord.route(K::grave,true,false)==E::consume);
    assert(chord.route(K::grave,false,false)==E::replay);
    for(bool prefixFirst:{true,false}){
        assert(chord.route(K::grave,true,false)==E::consume);
        assert(chord.route(K::one,true,false)==E::start);
        assert(chord.route(K::one,true,false,true)==E::consume);
        if(prefixFirst)assert(chord.route(K::grave,false,false)==E::consume);
        assert(chord.route(K::one,false,false)==E::release);
        if(!prefixFirst)assert(chord.route(K::grave,false,false)==E::consume);
        assert(chord.route(K::one,true,false)==E::pass);
    }
    std::puts("PASS: grave + 1, both release orders and repeat suppression");
    Editor empty;
    assert(qq::emptyLine(empty));
    assert(qq::zeroSize(nullptr,0));
    assert(!qq::zeroSize(nullptr,4));
    assert(!qq::zeroSize(empty.bounds,3));
    assert(!qq::zeroSize(empty.bounds,8));
    Editor other;
    other.focused=false;
    assert(!qq::emptyLine(other) && other.reads==0);
    Editor partial;
    partial.whole=false;
    assert(!qq::emptyLine(partial) && partial.reads==0);
    Editor actual;
    for(auto value:{L"",L"x",L"x\ufffc",L"\ufffc\ufffc"}){
        actual.text=value;
        assert(!qq::emptyLine(actual));
    }
    Editor attachment;
    attachment.child=true;
    assert(!qq::emptyLine(attachment));
    Editor image;
    image.bounds[2]=40;
    assert(!qq::emptyLine(image));
    image.bounds[2]=0;
    image.bounds[3]=1;
    assert(!qq::emptyLine(image));
    std::puts("PASS: QQ blank line, selection changes, other apps and attachments");
}
