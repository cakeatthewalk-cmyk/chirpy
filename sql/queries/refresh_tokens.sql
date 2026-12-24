-- name: CreateRefreshToken :one
insert into refresh_tokens(token, created_at, updated_at, user_id, expires_at)
values(
    $1,
    now(),
    now(),
    $2,
    $3
)
returning *;

-- name: GetRefreshToken :one
select rt.user_id from refresh_tokens rt where rt.token = $1 and rt.revoked_at is null and rt.expires_at > Now(); 

-- name: RevokeRefreshToken :exec
update refresh_tokens set revoked_at = now(), updated_at = now() where refresh_tokens.token = $1;