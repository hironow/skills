import time

kept = []


def test_grow_to_320_mib_and_stay():
    # 2 ms a MiB: on Linux the watcher must see the cap passed well before
    # the data limit, twice the cap, fails an allocation
    for _ in range(320):
        kept.append(bytearray(1 << 20))
        time.sleep(0.002)
    time.sleep(0.5)
