def next_revision(current: int) -> int:
    if current < 0:
        raise ValueError("negative revision")
    return current + 1
