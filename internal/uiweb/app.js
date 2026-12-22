// app.js runs capcom ui in the page: xterm.js full-window, wired to the websocket at /ws.
// Binary frames carry keys to the server and output to the terminal; a text frame
// {"cols":N,"rows":M} tells the server the terminal's size, after the socket opens and after
// every fit. A copy arrives in the output as OSC 52 and goes to the browser's clipboard. Cmd+C
// goes to the server as a key. When the socket closes, one line saying why replaces the terminal.
"use strict";

(function () {
  // closeCodeNormal is the server's close when the UI program ends.
  const closeCodeNormal = 1000;
  // closeCodeTooManySessions is the server's close when the session cap is reached.
  const closeCodeTooManySessions = 1013;
  // oscClipboard is the OSC sequence a program sets the terminal's clipboard with.
  const oscClipboard = 52;
  // commandCKey is Cmd+C as a terminal with the kitty keyboard protocol sends it.
  const commandCKey = "\x1b[99;9u";

  const endedNormally = "session ended; reload to open a new one";
  const endedOverCap =
    "too many browser sessions: at most 4 at once; close another tab and reload";
  const endedOtherwise =
    "the web UI stopped or the connection was lost; run capcom ui --web again or reload";

  const container = document.getElementById("terminal");
  // No theme is passed, so xterm.js keeps its default dark one.
  // The UI takes the mouse, so selecting in the page itself needs a modifier: Shift, or on a Mac
  // Option, which xterm.js leaves off by default. altClickMovesCursor is off because it would turn
  // an Option click into arrow keys once Option selects.
  const terminal = new Terminal({
    fontFamily: "monospace",
    macOptionClickForcesSelection: true,
    altClickMovesCursor: false,
  });
  const fitAddon = new FitAddon.FitAddon();
  terminal.loadAddon(fitAddon);
  terminal.open(container);
  fitAddon.fit();

  const scheme = window.location.protocol === "https:" ? "wss:" : "ws:";
  const socket = new WebSocket(scheme + "//" + window.location.host + "/ws");
  socket.binaryType = "arraybuffer";
  const encoder = new TextEncoder();

  function isOpen() {
    return socket.readyState === WebSocket.OPEN;
  }

  // sendBytes sends bytes as one binary frame while the socket is open.
  function sendBytes(bytes) {
    if (isOpen()) {
      socket.send(bytes);
    }
  }

  // fitAndSendSize fits the terminal to the window and sends its size as a text frame.
  function fitAndSendSize() {
    fitAddon.fit();
    if (isOpen()) {
      socket.send(JSON.stringify({ cols: terminal.cols, rows: terminal.rows }));
    }
  }

  // endedText is the line shown for a close with code.
  function endedText(code) {
    if (code === closeCodeTooManySessions) {
      return endedOverCap;
    }
    if (code === closeCodeNormal) {
      return endedNormally;
    }
    return endedOtherwise;
  }

  // clipboardText returns the text an OSC 52 payload, "<targets>;<base64 of UTF-8>", sets the
  // clipboard to, or "" when it sets none: a read request ("?"), another target or a payload that
  // does not decode.
  function clipboardText(payload) {
    const separator = payload.indexOf(";");
    const targets = payload.slice(0, separator);
    const encoded = payload.slice(separator + 1);
    if (separator < 0 || encoded === "?" || (targets !== "" && !targets.includes("c"))) {
      return "";
    }
    try {
      const bytes = Uint8Array.from(atob(encoded), function (character) {
        return character.charCodeAt(0);
      });
      return new TextDecoder("utf-8", { fatal: true }).decode(bytes);
    } catch {
      return "";
    }
  }

  // A read request is never answered, so nothing on the serving side learns what the clipboard
  // holds. A browser may refuse the write, as it does when the drag began too long ago: the session
  // goes on, and the manual names the way to copy then.
  terminal.parser.registerOscHandler(oscClipboard, function (payload) {
    const text = clipboardText(payload);
    if (text !== "" && navigator.clipboard) {
      navigator.clipboard.writeText(text).catch(function () {});
    }
    return true;
  });

  // xterm.js sends nothing for Cmd+C, so the page sends it, once per press. With text selected in
  // the page itself the key is left to the browser, which copies that text.
  function isCommandC(event) {
    return event.metaKey && !event.ctrlKey && !event.altKey && !event.shiftKey &&
      event.key.toLowerCase() === "c";
  }

  terminal.attachCustomKeyEventHandler(function (event) {
    if (event.type !== "keydown" || !isCommandC(event) || terminal.hasSelection()) {
      return true;
    }
    event.preventDefault();
    if (!event.repeat) {
      sendBytes(encoder.encode(commandCKey));
    }
    return false;
  });

  terminal.onData(function (data) {
    sendBytes(encoder.encode(data));
  });

  // onBinary carries bytes as a string of code points 0 to 255, one per byte.
  terminal.onBinary(function (data) {
    sendBytes(Uint8Array.from(data, function (character) {
      return character.charCodeAt(0) & 0xff;
    }));
  });

  socket.addEventListener("open", function () {
    fitAndSendSize();
    terminal.focus();
  });

  socket.addEventListener("message", function (event) {
    if (event.data instanceof ArrayBuffer) {
      terminal.write(new Uint8Array(event.data));
    }
  });

  socket.addEventListener("close", function (event) {
    window.removeEventListener("resize", fitAndSendSize);
    terminal.dispose();
    const line = document.createElement("div");
    line.className = "session-ended";
    line.textContent = endedText(event.code);
    container.replaceChildren(line);
  });

  window.addEventListener("resize", fitAndSendSize);
})();
