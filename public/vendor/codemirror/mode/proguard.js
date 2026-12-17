// ProGuard / R8 rule highlighting for cdx.
// This is a lightweight lexer, not a ProGuard rule validator.

(function(mod) {
  if (typeof exports == "object" && typeof module == "object") // CommonJS
    mod(require("../../lib/codemirror"));
  else if (typeof define == "function" && define.amd) // AMD
    define(["../../lib/codemirror"], mod);
  else // Plain browser env
    mod(CodeMirror);
})(function(CodeMirror) {
"use strict";

CodeMirror.defineMode("proguard", function() {
  function words(str) {
    var obj = {}, list = str.split(" ");
    for (var i = 0; i < list.length; ++i) obj[list[i]] = true;
    return obj;
  }

  var keywords = words(
    "abstract annotation class enum extends implements interface native private protected " +
    "public static final synchronized synthetic transient volatile if else");
  var punctuation = /[{}()\[\];,:=]/;

  function readQuoted(stream, quote) {
    while (!stream.eol()) {
      var ch = stream.next();
      if (ch == "\\" && !stream.eol()) stream.next();
      else if (ch == quote) break;
    }
    return "string";
  }

  return {
    startState: function() { return { rule: false }; },
    token: function(stream, state) {
      if (stream.sol()) state.rule = false;
      if (stream.eatSpace()) return null;

      var ch = stream.next();
      if (ch == "#") {
        stream.skipToEnd();
        return "comment";
      }
      if (ch == '"' || ch == "'") return readQuoted(stream, ch);
      if (ch == "-" && /[A-Za-z]/.test(stream.peek() || "")) {
        stream.eatWhile(/[A-Za-z0-9-]/);
        state.rule = true;
        return "keyword";
      }
      if (ch == "@") {
        stream.eatWhile(/[A-Za-z0-9_.$-]/);
        return "meta";
      }
      if (/[0-9]/.test(ch)) {
        stream.eatWhile(/[0-9A-Fa-fxX.]/);
        return "number";
      }
      if (punctuation.test(ch)) return "punctuation";

      var word = ch;
      while (!stream.eol() && !/[\s{}()\[\];,:=#"'@]/.test(stream.peek())) word += stream.next();
      if (keywords[word]) return "keyword";
      if (/[*?]/.test(word)) return "variable-3";
      return state.rule ? "variable-2" : "variable";
    },
    lineComment: "#"
  };
});

CodeMirror.defineMIME("text/x-proguard", "proguard");
});
