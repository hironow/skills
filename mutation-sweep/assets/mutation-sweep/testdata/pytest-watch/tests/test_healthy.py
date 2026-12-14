import threading


def test_the_watcher_thread_is_not_listed():
    assert [t.name for t in threading.enumerate()] == ["MainThread"]
