import ctypes
import os
import sys


def test_one_allocation_with_the_gil():
    libc = ctypes.PyDLL(None)
    interval = sys.getswitchinterval()
    with open(os.environ["SWEEP_FIXTURE_PHASE"], "wb", buffering=0) as phase:
        phase.write(b"entered")
        sys.setswitchinterval(10)
        try:
            held = bytearray(b"x") * (256 << 20)
            # PyDLL retains the GIL during the hold and the completion write.
            libc.usleep(500_000)
            libc.write(phase.fileno(), b"returned", 8)
            del held
        finally:
            sys.setswitchinterval(interval)
