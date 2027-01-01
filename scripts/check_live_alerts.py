"""Show that -live-alerts interrupts a waiting prompt without losing typed input.

Two real Door32 callers share one disposable world under --out. Broker waits at
the DOS-style prompt with a half-typed command while Atlas sends radio, attacks
and finally destroys the ship. Broker's screen is rebuilt as an 80-column
terminal shows it after each event.
"""
import argparse
import json
import msvcrt
import os
from pathlib import Path
import re
import time

from simulate_bbs_campaign import MAIN, ROOT, Caller, Campaign

PROMPT='Time: 29:55  Main Command (?=Help)? '


class AlertCaller(Caller):
    def launch_windows(self,options,*rest):super().launch_windows(options+['-colors','bright','-live-alerts'],*rest)


def screen(text):
    rows=[[]];column=i=0
    while i<len(text):
        escape=re.match(r'\x1b\[([0-9;?]*)([A-Za-z])',text[i:])
        if escape:
            i+=escape.end();argument,action=escape.groups()
            if action=='C':column=min(79,column+int(argument or 1))
            elif action=='K':del rows[-1][column:]
            elif action!='m':raise AssertionError(f'unexpected sequence {escape[0]!r}')
            continue
        char=text[i];i+=1
        if char=='\r':column=0
        elif char=='\n':rows.append([])
        elif char=='\b':column=max(0,column-1)
        else:
            if column==80:rows.append([]);column=0
            row=rows[-1];row.extend(' '*(column+1-len(row)));row[column]=char;column+=1
    return [''.join(row) for row in rows]


def wait(caller,seconds):
    end=time.monotonic()+seconds
    while time.monotonic()<end:caller.read(.1)


def edit(data,change):
    # The same lock and replacement the doors use.
    with (data/'world.lock').open('r+b') as guard:
        msvcrt.locking(guard.fileno(),msvcrt.LK_LOCK,1)
        try:
            world=json.loads((data/'world.json').read_bytes());change(world)
            staged=data/'edit.tmp';staged.write_text(json.dumps(world));os.replace(staged,data/'world.json')
        finally:
            guard.seek(0);msvcrt.locking(guard.fileno(),msvcrt.LK_UNLCK,1)


class Waiting:
    """Broker's rows since the last reset, starting from a clean prompt."""
    def __init__(self,caller):self.caller=caller;self.reset()
    def reset(self):self.mark=len(self.caller.raw)
    def check(self,typed,*expected):
        wait(self.caller,2.5)
        rows=screen(PROMPT+bytes(self.caller.raw[self.mark:]).decode('cp437'))
        shown='\n'.join(rows);print(shown,end='\n\n')
        # Join the last prompt's rows, which a long command wraps.
        last=max(i for i,row in enumerate(rows) if row.startswith('Time: '))
        line=''.join(row.ljust(80) for row in rows[last:]).rstrip()
        assert re.fullmatch(r'Time: \d+:\d\d  Main Command \(\?=Help\)\?'+re.escape((' '+typed).rstrip()),line),line
        for text in expected:assert shown.count(text)==1,f'{text!r} not shown once'
        return shown


def main():
    parser=argparse.ArgumentParser();parser.add_argument('--out',type=Path,required=True);args=parser.parse_args()
    campaign=Campaign(args.out,ROOT/'bin/yt.exe',36,20,32)
    atlas=AlertCaller(campaign,1,'Atlas',False,30,0);broker=AlertCaller(campaign,2,'Broker',True,30,1)

    def setup(world):
        for key in '12':world['Players'][key].update(Sector=5,Cloak=0)
        world['Players']['1']['Fighters']=900;world['Players']['2'].update(Fighters=100,Shields=50)
    edit(campaign.data,setup)
    wait(broker,2.5)

    def radio(text):
        atlas.send('radio Broker');atlas.expect(rb'\[y/N\] ');atlas.send('y')
        atlas.expect(rb'cancels\): ');atlas.send(text);atlas.expect(rb'-=> ');atlas.send('s');atlas.expect(MAIN)

    def attack(fighters):
        atlas.send(f'attack 2 {fighters}');atlas.expect(rb'\[y/N\] ');atlas.send('y');atlas.expect(MAIN)

    view=Waiting(broker);broker.send(b'inb')
    radio('Hello from Atlas');shown=view.check('inb','Hello from Atlas')
    assert shown.count('Main Command')==1,'the old prompt was left behind'
    attack(40);view.check('inb','Hello from Atlas','ALERT: Your ship was attacked!')
    mark=len(broker.raw);broker.send(b'ox\r');wait(broker,2)
    assert b'No matching radio messages' in bytes(broker.raw[mark:]),'the half-typed command was lost'

    view.reset();assert view.check('').count('\n')==0,'output without an event'
    long='radio Atlas this is a long line that runs past the edge'
    broker.send(long.encode());wait(broker,1);radio('Second');view.check(long,'Second')
    broker.send(b'\b'*len(long));wait(broker,1)

    edit(campaign.data,lambda world:world['Players']['2'].update(Fighters=0,Shields=0));wait(broker,2.5)
    view.reset();attack(200);view.check('','Atlas killed Broker!','Your ship was destroyed.')
    broker.send('i');wait(broker,2)
    assert broker.proc.poll()==1 and 'ship was destroyed' in broker.stderr_text(),broker.stderr_text()
    broker.closed=True;atlas.finish();print('Live alerts passed')


if __name__=='__main__':main()
