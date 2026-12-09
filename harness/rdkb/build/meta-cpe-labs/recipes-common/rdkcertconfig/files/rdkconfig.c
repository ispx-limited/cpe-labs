/*
 * File-backed rdkconfig for boards without secure storage. Credentials
 * are kept in plain files under /nvram/.keys, readable only by their
 * owner. Not for production: the point of rdkconfig is that they are
 * not kept in plain files.
 *
 * SPDX-License-Identifier: Apache-2.0
 */

#include <libgen.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include "rdkconfig.h"

#define KEYS_DIR "/nvram/.keys"

/* The TR-069 client saves and reads each password through different
 * temporary files; both name the same credential. */
static const struct { const char *ref; const char *cred; } names[] = {
    { "tempMSPwdFile",     "MgmtPwdID" },
    { "tmpMgmtPWDFile1",   "MgmtPwdID" },
    { "tempMSCRPwdFile",   "MgmtCRPwdID" },
    { "tmpMgmtPWDFile2",   "MgmtCRPwdID" },
    { "tempMSSTUNPwdFile", "MgmtCRSTUNPwdID" },
    { "tmpMgmtPWDFile3",   "MgmtCRSTUNPwdID" },
};

static int credpath( char *path, size_t sz, const char *refname ) {
    char ref[256];
    const char *cred;
    size_t i;

    if ( refname == NULL || strlen( refname ) >= sizeof( ref ) )
        return -1;
    strcpy( ref, refname );
    cred = basename( ref );
    for ( i = 0; i < sizeof( names ) / sizeof( names[0] ); i++ ) {
        if ( strcmp( cred, names[i].ref ) == 0 ) {
            cred = names[i].cred;
            break;
        }
    }
    if ( cred[0] == '\0' || cred[0] == '.' )
        return -1;
    return snprintf( path, sz, "%s/%s", KEYS_DIR, cred ) < (int)sz ? 0 : -1;
}

int rdkconfig_get( uint8_t **sbuff, size_t *sbuffsz, const char *refname ) {
    char path[512];
    FILE *fp;
    long sz;
    uint8_t *buf;

    if ( sbuff == NULL || sbuffsz == NULL || credpath( path, sizeof( path ), refname ) != 0 )
        return RDKCONFIG_FAIL;
    if ( ( fp = fopen( path, "rb" ) ) == NULL )
        return RDKCONFIG_FAIL;
    if ( fseek( fp, 0, SEEK_END ) != 0 || ( sz = ftell( fp ) ) < 0 || fseek( fp, 0, SEEK_SET ) != 0 ) {
        fclose( fp );
        return RDKCONFIG_FAIL;
    }
    if ( ( buf = calloc( (size_t)sz + 1, 1 ) ) == NULL ) {
        fclose( fp );
        return RDKCONFIG_FAIL;
    }
    if ( fread( buf, 1, (size_t)sz, fp ) != (size_t)sz ) {
        fclose( fp );
        free( buf );
        return RDKCONFIG_FAIL;
    }
    fclose( fp );
    *sbuff = buf;
    *sbuffsz = (size_t)sz;
    return RDKCONFIG_OK;
}

int rdkconfig_getStr( char **sbuff, size_t *sbuffsz, const char *refname ) {
    uint8_t *buf = NULL;
    size_t sz = 0;

    if ( rdkconfig_get( &buf, &sz, refname ) != RDKCONFIG_OK )
        return RDKCONFIG_FAIL;
    *sbuff = (char *)buf;
    *sbuffsz = sz + 1;
    return RDKCONFIG_OK;
}

int rdkconfig_set( const char *refname, uint8_t *sbuff, size_t sbuffsz ) {
    char path[512];
    FILE *fp;

    if ( sbuff == NULL || credpath( path, sizeof( path ), refname ) != 0 )
        return RDKCONFIG_FAIL;
    mkdir( KEYS_DIR, 0700 );
    umask( 077 );
    if ( ( fp = fopen( path, "wb" ) ) == NULL )
        return RDKCONFIG_FAIL;
    if ( fwrite( sbuff, 1, sbuffsz, fp ) != sbuffsz ) {
        fclose( fp );
        return RDKCONFIG_FAIL;
    }
    return fclose( fp ) == 0 ? RDKCONFIG_OK : RDKCONFIG_FAIL;
}

static void memwipe( volatile void *mem, size_t sz ) {
    volatile uint8_t *p = mem;
    while ( sz-- )
        *p++ = 0;
}

int rdkconfig_free( uint8_t **sbuff, size_t sbuffsz ) {
    if ( sbuff == NULL )
        return RDKCONFIG_FAIL;
    if ( *sbuff == NULL )
        return RDKCONFIG_OK;
    memwipe( *sbuff, sbuffsz );
    free( *sbuff );
    *sbuff = NULL;
    return RDKCONFIG_OK;
}

int rdkconfig_freeStr( char **sbuff, size_t sbuffsz ) {
    return rdkconfig_free( (uint8_t **)sbuff, sbuffsz );
}
