import time

kept = []


def test_keep_160_mib_for_a_while():
    kept.append(bytearray(160 << 20))
    time.sleep(0.2)
