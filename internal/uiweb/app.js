// app.js runs capcom ui in the page: xterm.js full-window, wired to the websocket at /ws.
// Binary frames carry keys to the server and output to the terminal; a text frame
// {"cols":N,"rows":M} tells the server the terminal's size, after the socket opens and after
// every fit. When the socket closes, one line saying why replaces the terminal.
"use strict";

(function () {
  // closeCodeNormal is the server's close when the UI program ends.
  const closeCodeNormal = 1000;
  // closeCodeTooManySessions is the server's close when the session cap is reached.
  const closeCodeTooManySessions = 1013;

  const endedNormally = "session ended; reload to open a new one";
  const endedOverCap =
    "too many browser sessions: at most 4 at once; close another tab and reload";
  const endedOtherwise =
    "the web UI stopped or the connection was lost; run capcom ui --web again or reload";

  const container = document.getElementById("terminal");
  // No theme is passed, so xterm.js keeps its default dark one.
  const terminal = new Terminal({ fontFamily: "monospace" });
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
