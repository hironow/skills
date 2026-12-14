mod adapter;
mod domain;

#[test]
fn dispatch_respects_the_attempt_limit() {
    assert_eq!(adapter::dispatch(2), "retry");
    assert_eq!(adapter::dispatch(3), "stop");
}
