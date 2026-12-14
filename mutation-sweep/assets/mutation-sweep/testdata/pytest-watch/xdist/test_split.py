import os


def test_runs_in_the_pytest_process_itself():
    assert "PYTEST_XDIST_WORKER" not in os.environ
