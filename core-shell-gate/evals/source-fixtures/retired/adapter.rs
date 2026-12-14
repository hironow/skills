use crate::domain::retryable;

pub fn dispatch(attempts: u32) -> &'static str {
    if retryable(attempts) {
        "retry"
    } else {
        "stop"
    }
}
