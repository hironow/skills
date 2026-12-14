import pytest


def test_one_call_past_twice_the_cap_raises_memory_error():
    with pytest.raises(MemoryError):
        bytearray(256 << 20)
