#!/bin/bash
cd /tmp
chmod +x /tmp/rfb.test
echo "=== :2 no security"
PSHELL_VNC_ADDR=127.0.0.1:5902 PSHELL_VNC_DISPLAY=:2 PSHELL_VNC_XEVLOG=/tmp/pshell-vnc/xev2.log PSHELL_VNC_RESIZE=1 /tmp/rfb.test -test.run Live -test.v -test.timeout 90s 2>&1 
echo "=== :3 VNC authentication"
PSHELL_VNC_ADDR=127.0.0.1:5903 PSHELL_VNC_DISPLAY=:3 PSHELL_VNC_PASSWORD=motty-pw /tmp/rfb.test -test.run Live -test.v -test.timeout 90s 2>&1 
