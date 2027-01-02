#pragma once
#include <cstddef>

// UI Automation may return no rectangles for off-screen text. Geometry alone
// cannot distinguish the empty line from a real selection or attachment.
namespace qq {
inline bool singleMarker(const wchar_t* value, std::size_t length) {
    return value && length==1 && value[0]==L'\ufffc';
}

inline bool zeroSize(const double* rects, std::size_t count) {
    if (count==0) return true;
    return count==4 && rects && rects[2]==0 && rects[3]==0;
}

template<class Editor>
bool emptyLine(Editor& editor) {
    return editor.focusedQQ() && editor.wholeDocument() && editor.singleMarker()
        && editor.noAttachment() && editor.zeroSizeRange();
}
}
