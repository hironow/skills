pub fn retryable(attempts: u32) -> bool {
    attempts < 3
}
