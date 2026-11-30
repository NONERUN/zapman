-- Test fixture: a catalog Lua file with the function quic_upgrade. It is
-- not the quic-upgrade.lua of zapret2; the tests only read its bytes.
function quic_upgrade(ctx, desync)
	return VERDICT_PASS
end
