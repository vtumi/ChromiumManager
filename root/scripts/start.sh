#!/bin/bash

nohup tint2 -c /defaults/tint2rc > /dev/null 2>&1 &
nohup /usr/bin/manager > /dev/null 2>&1 &
