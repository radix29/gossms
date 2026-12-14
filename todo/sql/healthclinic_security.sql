/*
    Security fixture: users, nested roles, ownership, explicit GRANT/DENY,
    application role, keys/certificate, credential and disabled RLS policy.
    Run after healthclinic_domains.sql and healthclinic_extension.sql.
    Rerunnable. Users/roles have explicit permissions and memberships;
    ownership reuses the reporting schema and existing roles.
    Random fixture passwords are not printed; no production key material.
*/
SET NOCOUNT ON;
SET XACT_ABORT ON;
SET ANSI_NULLS ON;
SET QUOTED_IDENTIFIER ON;
SET ANSI_PADDING ON;
SET ANSI_WARNINGS ON;
SET ARITHABORT ON;
SET CONCAT_NULL_YIELDS_NULL ON;
SET NUMERIC_ROUNDABORT OFF;

IF DB_NAME() IN (N'master',N'model',N'msdb',N'tempdb')
    THROW 51000, 'Connect to the installed HealthClinic fixture database.', 1;
IF OBJECT_ID(N'reporting.AuditLog',N'U') IS NULL
    THROW 51000, 'Install healthclinic_extension.sql first.', 1;
IF @@TRANCOUNT<>0
    THROW 51000, 'Run this topic without an outer transaction.', 1;
BEGIN TRY
    BEGIN TRANSACTION;

    IF DATABASE_PRINCIPAL_ID(N'clinic_owner') IS NULL CREATE USER clinic_owner WITHOUT LOGIN;
    IF DATABASE_PRINCIPAL_ID(N'clinic_reader_user') IS NULL CREATE USER clinic_reader_user WITHOUT LOGIN;
    -- Reuse the reporting schema and roles rather than add ownership-only schemas.
    IF DATABASE_PRINCIPAL_ID(N'clinic_writer') IS NULL CREATE ROLE clinic_writer AUTHORIZATION clinic_owner;
    IF DATABASE_PRINCIPAL_ID(N'clinic_reader') IS NULL CREATE ROLE clinic_reader AUTHORIZATION clinic_reader_user;
    IF EXISTS (SELECT 1 FROM sys.database_principals WHERE name=N'clinic_reader'
               AND owning_principal_id<>DATABASE_PRINCIPAL_ID(N'clinic_reader_user'))
        ALTER AUTHORIZATION ON ROLE::clinic_reader TO clinic_reader_user;
    IF (SELECT principal_id FROM sys.schemas WHERE name=N'reporting')<>DATABASE_PRINCIPAL_ID(N'clinic_writer')
        ALTER AUTHORIZATION ON SCHEMA::reporting TO clinic_writer;
    ALTER USER [clinic_owner] WITH DEFAULT_SCHEMA = [reporting];
    ALTER USER [clinic_reader_user] WITH DEFAULT_SCHEMA = [reporting];
    IF IS_ROLEMEMBER(N'clinic_writer',N'clinic_owner')<>1 ALTER ROLE clinic_writer ADD MEMBER clinic_owner;
    IF IS_ROLEMEMBER(N'clinic_reader',N'clinic_writer')<>1 ALTER ROLE clinic_reader ADD MEMBER clinic_writer;
    IF IS_ROLEMEMBER(N'clinic_reader',N'clinic_reader_user')<>1 ALTER ROLE clinic_reader ADD MEMBER clinic_reader_user;
    IF IS_ROLEMEMBER(N'db_datareader',N'clinic_reader')<>1 ALTER ROLE db_datareader ADD MEMBER clinic_reader;

    IF OBJECT_ID(N'reporting.ufn_VisibleRecord',N'IF') IS NULL
    EXEC(N'CREATE FUNCTION reporting.ufn_VisibleRecord(@RecordID int)
    RETURNS TABLE WITH SCHEMABINDING
    AS RETURN SELECT 1 AS Allowed WHERE @RecordID > 0;');
    IF OBJECT_ID(N'reporting.MedicalRecordPolicy',N'SP') IS NULL
    EXEC(N'CREATE SECURITY POLICY reporting.MedicalRecordPolicy
        ADD FILTER PREDICATE reporting.ufn_VisibleRecord(RecordID) ON dbo.MedicalRecords,
        ADD BLOCK PREDICATE reporting.ufn_VisibleRecord(RecordID) ON dbo.MedicalRecords AFTER INSERT
        WITH (STATE = OFF);');

    DECLARE @Password nvarchar(128) = N'Hc!9' + CONVERT(nvarchar(64), CRYPT_GEN_RANDOM(32), 2);
    IF NOT EXISTS (SELECT 1 FROM sys.symmetric_keys WHERE name=N'##MS_DatabaseMasterKey##')
        EXEC(N'CREATE MASTER KEY ENCRYPTION BY PASSWORD = N''' + @Password + N''';');
    IF CERT_ID(N'HealthClinicCertificate') IS NULL
    CREATE CERTIFICATE HealthClinicCertificate AUTHORIZATION clinic_owner
        WITH SUBJECT = N'HealthClinic synthetic fixture', EXPIRY_DATE = '20991231';
    IF ASYMKEY_ID(N'HealthClinicAsymmetricKey') IS NULL
    CREATE ASYMMETRIC KEY HealthClinicAsymmetricKey AUTHORIZATION clinic_reader_user
        WITH ALGORITHM = RSA_2048;
    IF KEY_GUID(N'HealthClinicSymmetricKey') IS NULL
    CREATE SYMMETRIC KEY HealthClinicSymmetricKey AUTHORIZATION clinic_owner
        WITH ALGORITHM = AES_256 ENCRYPTION BY CERTIFICATE HealthClinicCertificate;
    IF DATABASE_PRINCIPAL_ID(N'HealthClinicApp') IS NULL
    EXEC(N'CREATE APPLICATION ROLE [HealthClinicApp] WITH PASSWORD = N''' + @Password
        + N''', DEFAULT_SCHEMA = [reporting];');
    IF NOT EXISTS (SELECT 1 FROM sys.database_scoped_credentials WHERE name=N'HealthClinicCredential')
    EXEC(N'CREATE DATABASE SCOPED CREDENTIAL [HealthClinicCredential]
        WITH IDENTITY = N''HealthClinic metadata fixture'', SECRET = N''' + @Password + N''';');

    GRANT VIEW DEFINITION TO clinic_reader;
    GRANT VIEW DEFINITION ON SCHEMA::dbo TO clinic_reader;
    GRANT SELECT ON SCHEMA::reporting TO clinic_reader;
    GRANT EXECUTE ON OBJECT::dbo.usp_BookAppointment TO clinic_writer;
    GRANT EXECUTE ON OBJECT::dbo.usp_AddMedicalRecord TO clinic_writer;
    GRANT EXECUTE ON OBJECT::dbo.usp_GetDoctorSchedule TO clinic_writer;
    GRANT INSERT, UPDATE, DELETE ON OBJECT::dbo.Appointments TO clinic_writer;
    GRANT ALTER ON OBJECT::dbo.Appointments TO clinic_writer;
    GRANT SELECT ON OBJECT::dbo.vw_UnpaidInvoices TO clinic_writer WITH GRANT OPTION;
    GRANT SELECT ON OBJECT::dbo.Patients TO clinic_owner WITH GRANT OPTION;
    GRANT SELECT ON OBJECT::dbo.vw_UnpaidInvoices TO clinic_reader_user;
    DENY SELECT ON OBJECT::dbo.Patients(Email) TO clinic_reader_user;
    DENY SELECT ON OBJECT::dbo.vw_PatientHistory TO clinic_reader_user;
    GRANT EXECUTE ON OBJECT::dbo.usp_GetDoctorSchedule TO clinic_reader_user;
    GRANT EXECUTE ON OBJECT::reporting.usp_RefreshPatientSummary TO clinic_writer;
    GRANT EXECUTE ON OBJECT::reporting.ufn_DoctorDepth TO clinic_reader_user;
    GRANT REFERENCES, VIEW DEFINITION ON TYPE::reporting.PhoneNumber TO clinic_reader_user;
    GRANT REFERENCES ON TYPE::reporting.PatientIDs TO clinic_reader;
    GRANT EXECUTE, REFERENCES ON TYPE::reporting.PatientIDs TO clinic_owner;
    GRANT REFERENCES, VIEW DEFINITION ON XML SCHEMA COLLECTION::reporting.EventSchema TO clinic_reader_user;
    -- clinic_writer already controls EventSchema through ownership of reporting.
    -- Standalone rules/defaults do not support object GRANTs; schema visibility applies.
    GRANT VIEW DEFINITION ON SCHEMA::reporting TO clinic_reader_user;
    GRANT UPDATE ON OBJECT::reporting.AuditSequence TO clinic_writer;
    GRANT CONTROL ON CERTIFICATE::HealthClinicCertificate TO clinic_writer;
    GRANT VIEW DEFINITION ON ASYMMETRIC KEY::HealthClinicAsymmetricKey TO clinic_owner;
    GRANT VIEW DEFINITION ON SYMMETRIC KEY::HealthClinicSymmetricKey TO clinic_reader_user;
    GRANT EXECUTE ON SCHEMA::reporting TO HealthClinicApp;
    GRANT SELECT ON OBJECT::dbo.vw_UnpaidInvoices TO HealthClinicApp;
    GRANT SELECT ON SCHEMA::reporting TO HealthClinicApp;
    GRANT EXECUTE, REFERENCES ON TYPE::reporting.PatientIDs TO HealthClinicApp;

    -- Object permissions populate both the objects and their principals.
    DECLARE @Schema sysname,@Object sysname,@Type char(2),@Sql nvarchar(max);
    DECLARE object_permissions CURSOR LOCAL FAST_FORWARD FOR
        SELECT SCHEMA_NAME(schema_id),name,type FROM sys.objects
        WHERE parent_object_id=0 AND
          ((schema_id=SCHEMA_ID(N'reporting') AND type IN('U','V','P','FN','IF','TF','SN'))
           OR (schema_id=SCHEMA_ID(N'dbo') AND type IN('U','V','P') AND name IN
            (N'Appointments',N'Doctors',N'Invoices',N'LoadGen_Scratch',N'MedicalRecords',
             N'Medications',N'Patients',N'Pictures',N'Prescriptions',N'Specializations',
             N'vw_PatientHistory',N'vw_UnpaidInvoices',N'vw_UpcomingAppointments',
             N'usp_AddMedicalRecord',N'usp_BookAppointment',N'usp_GetDoctorSchedule')))
        ORDER BY schema_id,name;
    OPEN object_permissions;
    FETCH NEXT FROM object_permissions INTO @Schema,@Object,@Type;
    WHILE @@FETCH_STATUS=0
    BEGIN
        SET @Sql=N'GRANT '+CASE WHEN @Type IN('P','FN') THEN N'EXECUTE' ELSE N'SELECT' END
            +N' ON OBJECT::'+QUOTENAME(@Schema)+N'.'+QUOTENAME(@Object)+N' TO '
            +CASE WHEN @Type IN('P','FN') THEN N'clinic_writer' ELSE N'clinic_reader' END+N';';
        EXEC(@Sql);
        FETCH NEXT FROM object_permissions INTO @Schema,@Object,@Type;
    END;
    CLOSE object_permissions;
    DEALLOCATE object_permissions;

    IF CONVERT(int,SERVERPROPERTY('EngineEdition')) IN(2,3,4)
    BEGIN
        IF NOT EXISTS (SELECT 1 FROM sys.service_message_types WHERE name=N'HealthClinicMessage')
            CREATE MESSAGE TYPE HealthClinicMessage AUTHORIZATION clinic_owner
                VALIDATION=VALID_XML WITH SCHEMA COLLECTION reporting.EventSchema;
        IF EXISTS (SELECT 1 FROM sys.service_message_types WHERE name=N'HealthClinicMessage'
                   AND ISNULL(xml_collection_id,0)<>(SELECT xml_collection_id FROM sys.xml_schema_collections
                       WHERE schema_id=SCHEMA_ID(N'reporting') AND name=N'EventSchema'))
            ALTER MESSAGE TYPE HealthClinicMessage VALIDATION=VALID_XML WITH SCHEMA COLLECTION reporting.EventSchema;
        IF NOT EXISTS (SELECT 1 FROM sys.service_contracts WHERE name=N'HealthClinicContract')
            CREATE CONTRACT HealthClinicContract AUTHORIZATION clinic_owner(HealthClinicMessage SENT BY ANY);
        IF OBJECT_ID(N'reporting.AppointmentQueue',N'SQ') IS NULL
            CREATE QUEUE reporting.AppointmentQueue WITH STATUS=OFF,RETENTION=OFF;
        IF NOT EXISTS (SELECT 1 FROM sys.services WHERE name=N'HealthClinicService')
            CREATE SERVICE HealthClinicService AUTHORIZATION clinic_owner ON QUEUE reporting.AppointmentQueue(HealthClinicContract);
        IF NOT EXISTS (SELECT 1 FROM sys.routes WHERE name=N'HealthClinicRoute')
            CREATE ROUTE HealthClinicRoute AUTHORIZATION clinic_owner WITH SERVICE_NAME=N'HealthClinicService',ADDRESS=N'LOCAL';
        IF NOT EXISTS (SELECT 1 FROM sys.remote_service_bindings WHERE name=N'HealthClinicBinding')
            CREATE REMOTE SERVICE BINDING HealthClinicBinding AUTHORIZATION clinic_owner
                TO SERVICE N'HealthClinicService' WITH USER=clinic_owner,ANONYMOUS=ON;
        IF NOT EXISTS (SELECT 1 FROM sys.conversation_priorities WHERE name=N'HealthClinicPriority')
            CREATE BROKER PRIORITY HealthClinicPriority FOR CONVERSATION SET
                (CONTRACT_NAME=HealthClinicContract,LOCAL_SERVICE_NAME=HealthClinicService,
                 REMOTE_SERVICE_NAME=N'HealthClinicService',PRIORITY_LEVEL=5);
        GRANT RECEIVE ON OBJECT::reporting.AppointmentQueue TO clinic_reader;
        GRANT SEND ON SERVICE::HealthClinicService TO clinic_writer;
    END;

    COMMIT TRANSACTION;
END TRY
BEGIN CATCH
    IF XACT_STATE() <> 0 ROLLBACK TRANSACTION;
    THROW;
END CATCH;
GO
/*
    OPTIONAL: Always Encrypted: REAL provider/path and wrapped CEK required.
    This recipe adds nullable Patients.DemoSecret.
    Default NULL does nothing. To add one later, select/run THIS batch only,
    set @Feature to one of: encrypted, and supply real prerequisites below.
    No features/configuration are enabled automatically. Opt-in DDL is not
    globally atomic; inspect partial objects before retrying a failed recipe.
*/
SET NOCOUNT ON;
DECLARE @Feature varchar(32) = NULL;
DECLARE @MasterKeyProvider sysname = NULL, @MasterKeyPath nvarchar(4000) = NULL;
DECLARE @WrappedColumnKey varbinary(max) = NULL;
DECLARE @Sql nvarchar(max);

IF @Feature IS NULL RETURN;
IF @Feature NOT IN ('encrypted')
    THROW 51000, 'Unknown optional feature for this topic.', 1;
IF OBJECT_ID(N'reporting.AuditLog',N'U') IS NULL
    THROW 51000, 'Connect to the installed disposable HealthClinic fixture.', 1;
IF @Feature = 'encrypted'
BEGIN
    IF @MasterKeyProvider IS NULL OR @MasterKeyPath IS NULL
        OR @WrappedColumnKey IS NULL OR DATALENGTH(@WrappedColumnKey)=0
        THROW 51000, 'Supply a real CMK provider/path and correctly wrapped CEK bytes.', 1;
    SET @Sql=N'CREATE COLUMN MASTER KEY [HealthClinicCMK] WITH
        (KEY_STORE_PROVIDER_NAME=N''' + REPLACE(@MasterKeyProvider,N'''',N'''''')
        + N''', KEY_PATH=N''' + REPLACE(@MasterKeyPath,N'''',N'''''') + N''');
    CREATE COLUMN ENCRYPTION KEY [HealthClinicCEK] WITH VALUES
        (COLUMN_MASTER_KEY=[HealthClinicCMK], ALGORITHM=N''RSA_OAEP'',
         ENCRYPTED_VALUE=' + CONVERT(nvarchar(max),@WrappedColumnKey,1) + N');
    ALTER TABLE dbo.Patients ADD DemoSecret nvarchar(32) COLLATE Latin1_General_BIN2
        ENCRYPTED WITH (COLUMN_ENCRYPTION_KEY=[HealthClinicCEK], ENCRYPTION_TYPE=DETERMINISTIC,
                       ALGORITHM=''AEAD_AES_256_CBC_HMAC_SHA_256'') NULL;';
    EXEC(@Sql);
END;
